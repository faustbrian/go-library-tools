package gates

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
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
// Commit-bound entries only reach the history scan and path-bound entries only
// reach the current-tree scan, so one entry never suppresses a finding in every
// commit that shares its path, rule and line.
type repositoryGitleaksIgnore struct {
	history, current []string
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
		if strings.Count(value, ":") == 3 {
			ignore.history = append(ignore.history, value)
		} else {
			ignore.current = append(ignore.current, value)
		}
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
		!strings.ContainsAny(name, "\\*?[]{}") && gitleaksIgnoreRule.MatchString(rule) &&
		gitleaksIgnoreLine.MatchString(line)
}

// writeGitleaksIgnores gives each scan its own task-owned ignore directory.
// The scanner never reads the repository's own file.
func writeGitleaksIgnores(ignoreRoot string, ignore repositoryGitleaksIgnore) (history, current string, err error) {
	history, current = filepath.Join(ignoreRoot, "history-ignore"), filepath.Join(ignoreRoot, "current-ignore")
	for directory, entries := range map[string][]string{history: ignore.history, current: ignore.current} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			return "", "", errors.New("create gitleaks ignore directory")
		}
		if len(entries) == 0 {
			continue
		}
		content := strings.Join(entries, "\n") + "\n"
		// #nosec G304 -- the path is beneath the freshly created task-owned ignore root
		file, err := os.OpenFile(filepath.Join(directory, repositoryGitleaksIgnoreName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return "", "", errors.New("create gitleaks ignore file")
		}
		_, writeErr := io.WriteString(file, content)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return "", "", errors.New("write gitleaks ignore file")
		}
	}
	return history, current, nil
}
