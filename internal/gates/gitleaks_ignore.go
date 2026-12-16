package gates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	gitleaksTool                 = "github.com/zricethezav/gitleaks/v8@" + gitleaksVersion
	maximumGitleaksIgnoreBytes   = 1 << 20
	maximumGitleaksIgnoreEntries = 10_000
	repositoryGitleaksIgnoreName = ".gitleaksignore"
)

var (
	errRepositoryGitleaksIgnore = errors.New("security-policy: repository .gitleaksignore must be a regular file of exact gitleaks finding fingerprints")
	gitleaksIgnoreCommit        = regexp.MustCompile(`^[0-9a-f]{40}$`)
	gitleaksIgnoreRule          = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	gitleaksIgnoreLine          = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,8})$`)
)

// repositoryGitleaksIgnore holds a repository's reviewed exact fingerprints.
// Both scans receive every entry and use gitleaks' own matching: a path-bound
// entry suppresses that exact path, rule and line in history and the current
// tree, so it survives squash merges, while a commit-bound entry suppresses
// only that commit's finding.
type repositoryGitleaksIgnore struct {
	entries []string
}

// loadRepositoryGitleaksIgnore reads the repository-root ignore file once.
// A directory with that name is not an ignore file and suppresses nothing.
func loadRepositoryGitleaksIgnore(root string) (repositoryGitleaksIgnore, error) {
	sourceRoot, err := os.OpenRoot(root)
	if err != nil {
		return repositoryGitleaksIgnore{}, errors.New("inspect repository-owned .gitleaksignore")
	}
	defer sourceRoot.Close()
	info, err := sourceRoot.Lstat(repositoryGitleaksIgnoreName)
	if errors.Is(err, fs.ErrNotExist) {
		return repositoryGitleaksIgnore{}, nil
	}
	if err != nil {
		return repositoryGitleaksIgnore{}, errors.New("inspect repository-owned .gitleaksignore")
	}
	if info.IsDir() {
		return repositoryGitleaksIgnore{}, nil
	}
	if !info.Mode().IsRegular() || info.Size() > maximumGitleaksIgnoreBytes {
		return repositoryGitleaksIgnore{}, errRepositoryGitleaksIgnore
	}
	file, err := sourceRoot.Open(repositoryGitleaksIgnoreName)
	if err != nil {
		return repositoryGitleaksIgnore{}, errors.New("inspect repository-owned .gitleaksignore")
	}
	opened, statErr := file.Stat()
	content, readErr := io.ReadAll(io.LimitReader(file, maximumGitleaksIgnoreBytes+1))
	closeErr := file.Close()
	if statErr != nil || readErr != nil || closeErr != nil {
		return repositoryGitleaksIgnore{}, errors.New("inspect repository-owned .gitleaksignore")
	}
	if !os.SameFile(info, opened) {
		return repositoryGitleaksIgnore{}, errRepositoryGitleaksIgnore
	}
	return parseGitleaksIgnore(content)
}

// parseGitleaksIgnore accepts blank lines, # comments and exact v8 gitleaks
// fingerprints: commit:path:rule:line for history findings and path:rule:line
// for current-tree findings. Diagnostics name only the line number.
func parseGitleaksIgnore(content []byte) (repositoryGitleaksIgnore, error) {
	if len(content) > maximumGitleaksIgnoreBytes {
		return repositoryGitleaksIgnore{}, errRepositoryGitleaksIgnore
	}
	var ignore repositoryGitleaksIgnore
	seen := make(map[string]bool)
	for index, line := range bytes.Split(content, []byte("\n")) {
		value := string(line)
		if value == "" || strings.HasPrefix(value, "#") {
			continue
		}
		if len(seen) == maximumGitleaksIgnoreEntries {
			return repositoryGitleaksIgnore{}, fmt.Errorf("%w (more than %d entries)", errRepositoryGitleaksIgnore, maximumGitleaksIgnoreEntries)
		}
		if seen[value] || !validGitleaksFingerprint(value) {
			return repositoryGitleaksIgnore{}, fmt.Errorf("%w (line %d)", errRepositoryGitleaksIgnore, index+1)
		}
		seen[value] = true
		ignore.entries = append(ignore.entries, value)
	}
	return ignore, nil
}

func validGitleaksFingerprint(value string) bool {
	if !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) || strings.TrimSpace(value) != value {
		return false
	}
	fields := strings.Split(value, ":")
	switch len(fields) {
	case 4:
		if !gitleaksIgnoreCommit.MatchString(fields[0]) {
			return false
		}
		fields = fields[1:]
	case 3:
	default:
		return false
	}
	name, rule, line := fields[0], fields[1], fields[2]
	return fs.ValidPath(name) && name != "." && filepath.ToSlash(name) == name &&
		!strings.HasPrefix(name, "#") && !strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) &&
		!strings.ContainsAny(name, "\\*?[]{}") && gitleaksIgnoreRule.MatchString(rule) &&
		gitleaksIgnoreLine.MatchString(line)
}

// writeGitleaksIgnore writes the validated entries to the task-owned ignore
// root that both scans read. The scanner never reads the repository's file.
func writeGitleaksIgnore(ignoreRoot string, ignore repositoryGitleaksIgnore) error {
	if len(ignore.entries) == 0 {
		return nil
	}
	// #nosec G304 -- the path is beneath the freshly created task-owned ignore root
	file, err := os.OpenFile(filepath.Join(ignoreRoot, repositoryGitleaksIgnoreName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.New("create gitleaks ignore file")
	}
	_, writeErr := io.WriteString(file, strings.Join(ignore.entries, "\n")+"\n")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.New("write gitleaks ignore file")
	}
	return nil
}

// The fingerprint template emits only gitleaks' commit:path:rule:line or
// path:rule:line identities, never match or secret text. Each identity is Go
// quoted, so a path containing a newline cannot split one finding into two
// plausible lines.
const gitleaksFingerprintTemplate = "{{range .}}{{printf \"%q\" .Fingerprint}}\n{{end}}"

type gitleaksFingerprintOutput struct {
	data bytes.Buffer
	boundedProcessOutput
}

func (output *gitleaksFingerprintOutput) Write(value []byte) (int, error) {
	n, err := output.boundedProcessOutput.Write(value)
	if !output.didOverflow() {
		_, _ = output.data.Write(value)
	}
	return n, err
}

// SecretFingerprints prints the exact fingerprint of every finding the
// repository secret scan still reports after the repository's ignore entries,
// one per line, so a reviewed false positive can be added to .gitleaksignore.
// It runs the same bounded snapshots and generated policy as Secrets. A finding
// whose fingerprint cannot be an accepted entry, such as a path containing ':'
// or a SHA-256 commit, is skipped and only counted in a closing # comment, so
// the output still parses as an ignore file.
func (runner Runner) SecretFingerprints(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	output := runner.Output
	if output == nil {
		output = io.Discard
	}
	var fingerprints []string
	seen := make(map[string]bool)
	skipped := 0
	cleanupTools := runner.ownCompilerTools()
	err := runner.withGitleaksScans(ctx, func(stage, directory string, environment map[string]string, args []string) (result error) {
		template, cleanup, err := runner.createOwnedPolicy("gitleaks fingerprints", "gitleaks-fingerprints-*.tmpl", gitleaksFingerprintTemplate)
		if err != nil {
			return err
		}
		defer func() { result = errors.Join(result, cleanup()) }()
		args = append(slices.Clone(args), "--exit-code=42", "--report-format=template", "--report-path=-", "--report-template", template)
		return runner.withCompilerTool(ctx, gitleaksCompilerTool, func(binary string) error {
			stdout := &gitleaksFingerprintOutput{}
			stdout.limit = maximumSecurityProcessOutput
			stderr := &boundedProcessOutput{limit: maximumSecurityProcessOutput, terminalLine: "exit status 42"}
			defer func() { clear(stdout.data.Bytes()); stdout.data.Reset() }()
			scannerEnvironment := map[string]string{"GOWORK": "off"}
			maps.Copy(scannerEnvironment, environment)
			runErr := runner.Executor.Run(ctx, Command{
				cacheClass: verifierCache, Name: binary, Args: args,
				Dir: directory, Env: scannerEnvironment, boundedScanner: true, Stdout: stdout, Stderr: stderr,
			})
			if stdout.didOverflow() || stderr.didOverflow() {
				return fmt.Errorf("%s: gitleaks fingerprint output exceeded %d bytes", stage, maximumSecurityProcessOutput)
			}
			// A built scanner reports findings through its own exit status.
			var status interface{ ExitCode() int }
			findings := errors.As(runErr, &status) && status.ExitCode() == 42
			if runErr != nil && (ctx.Err() != nil || (!findings && !stderr.matchedTerminalLine())) {
				return errors.Join(fmt.Errorf("%s: gitleaks fingerprint scan failed", stage), ctx.Err())
			}
			for _, line := range strings.Split(stdout.data.String(), "\n") {
				if line == "" {
					continue
				}
				fingerprint, err := strconv.Unquote(line)
				if err != nil || !strings.HasPrefix(line, "\"") {
					return fmt.Errorf("%s: gitleaks fingerprint output is malformed", stage)
				}
				// History findings carry a commit and current-tree findings do not;
				// anything else, such as a current-tree path that itself looks like
				// commit:path, is counted rather than printed as the wrong kind.
				fields := 3
				if stage == "secrets-history" {
					fields = 4
				}
				if !validGitleaksFingerprint(fingerprint) || strings.Count(fingerprint, ":") != fields-1 {
					skipped++
					continue
				}
				if !seen[fingerprint] {
					seen[fingerprint] = true
					fingerprints = append(fingerprints, fingerprint)
				}
			}
			return nil
		})
	})
	err = errors.Join(err, cleanupTools())
	if err != nil {
		return err
	}
	for _, fingerprint := range fingerprints {
		if _, err := fmt.Fprintln(output, fingerprint); err != nil {
			return fmt.Errorf("write secret fingerprints: %w", err)
		}
	}
	if skipped > 0 {
		if _, err := fmt.Fprintf(output, "# %d finding(s) have fingerprints that cannot be .gitleaksignore entries and were not printed\n", skipped); err != nil {
			return fmt.Errorf("write secret fingerprints: %w", err)
		}
	}
	return nil
}
