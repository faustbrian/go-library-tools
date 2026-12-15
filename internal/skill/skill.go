// Package skill renders the using-golib agent skill for applications that
// consume golib modules. The skill points coding tools at the README and docs
// shipped inside the exact module versions an application's go.mod selects,
// resolved through the Go module cache. Rendering is deterministic and reads
// only the supplied consumer catalog; Write and Check own their directory I/O.
package skill

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Name is the skill directory and frontmatter name.
const Name = "using-golib"

// MaxCatalogBytes bounds the consumer catalog accepted by Render.
const MaxCatalogBytes = 64 << 20

const maxModules = 4096

// ErrInvalidCatalog reports a catalog that is not a usable consumer view.
var ErrInvalidCatalog = errors.New("skill: invalid consumer catalog")

// ErrStale reports a checked-in skill that differs from the rendered one.
var ErrStale = errors.New("skill: checked-in files differ from the catalog")

// File is one rendered skill file.
type File struct {
	// Path is slash-separated and relative to the skill directory.
	Path string
	// Mode is the permission the file is written with.
	Mode fs.FileMode
	// Content is the exact file bytes.
	Content []byte
}

type catalog struct {
	View    string          `json:"view"`
	Modules []catalogModule `json:"modules"`
}

type catalogModule struct {
	ModulePath string `json:"module_path"`
	Directory  string `json:"directory"`
	Cohesion   struct {
		Family          string `json:"family"`
		Responsibility  string `json:"responsibility"`
		LifecycleStatus string `json:"lifecycle_status"`
		Documentation   struct {
			README   *string `json:"readme"`
			Adoption *string `json:"adoption"`
		} `json:"documentation"`
	} `json:"cohesion"`
}

var (
	modulePathPattern = regexp.MustCompile(`^github\.com/faustbrian/go-[a-z0-9-]+(/[a-z0-9._-]+)*$`)
	majorElement      = regexp.MustCompile(`^v[0-9]+$`)
	documentPattern   = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*\.md$`)
)

type row struct {
	family, module, task, guides string
	major                        int
	deprecated                   bool
}

// Render returns the skill files for a consumer catalog, sorted by path.
// Module paths are listed without major-version suffixes, because the
// installed major comes from the application's go.mod at lookup time.
func Render(catalogJSON []byte) ([]File, error) {
	if len(catalogJSON) > MaxCatalogBytes {
		return nil, fmt.Errorf("%w: catalog exceeds %d bytes", ErrInvalidCatalog, MaxCatalogBytes)
	}
	var parsed catalog
	if err := json.Unmarshal(catalogJSON, &parsed); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidCatalog, err)
	}
	if parsed.View != "consumer" {
		return nil, fmt.Errorf("%w: view %q, want consumer", ErrInvalidCatalog, parsed.View)
	}
	if len(parsed.Modules) == 0 || len(parsed.Modules) > maxModules {
		return nil, fmt.Errorf("%w: %d modules, want 1 through %d", ErrInvalidCatalog, len(parsed.Modules), maxModules)
	}
	rows := make([]row, 0, len(parsed.Modules))
	index := make(map[string]int, len(parsed.Modules))
	for _, module := range parsed.Modules {
		item, err := moduleRow(module)
		if err != nil {
			return nil, err
		}
		// Several majors of one module share a base path; keep the highest.
		if existing, seen := index[item.module]; seen {
			if item.major > rows[existing].major {
				rows[existing] = item
			}
			continue
		}
		index[item.module] = len(rows)
		rows = append(rows, item)
	}
	slices.SortFunc(rows, func(left, right row) int {
		return cmp.Or(cmp.Compare(left.family, right.family), cmp.Compare(left.module, right.module))
	})
	return []File{
		{Path: "SKILL.md", Mode: 0o644, Content: []byte(skillDocument)},
		{Path: "references/packages.md", Mode: 0o644, Content: packageTable(rows)},
		{Path: "scripts/golib-docs", Mode: 0o755, Content: []byte(docsScript)},
	}, nil
}

func moduleRow(module catalogModule) (row, error) {
	if !modulePathPattern.MatchString(module.ModulePath) {
		return row{}, fmt.Errorf("%w: module path %q", ErrInvalidCatalog, module.ModulePath)
	}
	family := module.Cohesion.Family
	task := strings.TrimSpace(module.Cohesion.Responsibility)
	if family == "" || task == "" || strings.ContainsAny(task+family, "|\n\r") {
		return row{}, fmt.Errorf("%w: module %s needs a single-line family and responsibility", ErrInvalidCatalog, module.ModulePath)
	}
	var guides []string
	for _, document := range []*string{module.Cohesion.Documentation.README, module.Cohesion.Documentation.Adoption} {
		if document == nil {
			continue
		}
		guide, err := guideReference(moduleRelative(module.Directory, *document))
		if err != nil {
			return row{}, fmt.Errorf("%w: module %s guide %q", ErrInvalidCatalog, module.ModulePath, *document)
		}
		if !slices.Contains(guides, guide) {
			guides = append(guides, guide)
		}
	}
	if len(guides) == 0 {
		guides = []string{"`README.md`"}
	}
	return row{
		family: family, module: BasePath(module.ModulePath), task: task, major: majorOf(module.ModulePath),
		guides: strings.Join(guides, ", "), deprecated: module.Cohesion.LifecycleStatus == "deprecated",
	}, nil
}

// moduleRelative makes a repository-relative guide path relative to a nested
// module's own directory, which is the directory the module cache holds.
func moduleRelative(directory, document string) string {
	if directory == "" || directory == "." {
		return document
	}
	return strings.TrimPrefix(document, strings.TrimSuffix(directory, "/")+"/")
}

// guideReference renders a module-relative Markdown path as code and an
// absolute HTTPS guide, such as a pinned migration note, as a link.
func guideReference(document string) (string, error) {
	if strings.HasPrefix(document, "https://") {
		parsed, err := url.Parse(document)
		if err != nil || parsed.Host == "" || strings.ContainsAny(document, " |()<>`") {
			return "", ErrInvalidCatalog
		}
		return "[" + path.Base(parsed.Path) + "](" + document + ")", nil
	}
	if !documentPattern.MatchString(document) || strings.Contains(document, "..") {
		return "", ErrInvalidCatalog
	}
	return "`" + document + "`", nil
}

// majorOf returns the highest major-version element after the repository,
// or 1 when the path has none.
func majorOf(modulePath string) int {
	major := 1
	for index, element := range strings.Split(modulePath, "/") {
		if index >= 3 && majorElement.MatchString(element) {
			if value, err := strconv.Atoi(element[1:]); err == nil && value > major {
				major = value
			}
		}
	}
	return major
}

// BasePath removes major-version path elements after the repository, so
// github.com/faustbrian/go-postgres/v3 becomes github.com/faustbrian/go-postgres.
func BasePath(modulePath string) string {
	elements := strings.Split(modulePath, "/")
	kept := elements[:0:0]
	for index, element := range elements {
		if index >= 3 && majorElement.MatchString(element) {
			continue
		}
		kept = append(kept, element)
	}
	return strings.Join(kept, "/")
}

func packageTable(rows []row) []byte {
	var output bytes.Buffer
	output.WriteString(packagesHeader)
	family := ""
	for _, item := range rows {
		if item.family != family {
			family = item.family
			fmt.Fprintf(&output, "\n## %s\n\n| Task | Module | Start with |\n| --- | --- | --- |\n", family)
		}
		task := item.task
		if item.deprecated {
			task = "Deprecated: " + task
		}
		fmt.Fprintf(&output, "| %s | `%s` | %s |\n", task, item.module, item.guides)
	}
	return output.Bytes()
}

// Write replaces the skill files under directory, creating it as needed. It
// writes only the rendered paths, confined to directory, and leaves other
// files untouched.
func Write(directory string, files []File) error {
	var root *os.Root
	err := os.MkdirAll(directory, 0o750)
	if err == nil {
		root, err = os.OpenRoot(directory)
	}
	if err != nil {
		return fmt.Errorf("skill: create %s: %w", directory, err)
	}
	defer func() { _ = root.Close() }()
	for _, file := range files {
		target := filepath.FromSlash(file.Path)
		// Chmod applies the exact mode to an existing file and under any umask.
		err = root.MkdirAll(filepath.Dir(target), 0o750)
		if err == nil {
			err = root.WriteFile(target, file.Content, file.Mode)
		}
		if err == nil {
			err = root.Chmod(target, file.Mode)
		}
		if err != nil {
			return fmt.Errorf("skill: write %s: %w", filepath.Join(directory, target), err)
		}
	}
	return nil
}

// Check reports ErrStale, naming every differing path, when the files under
// directory do not match files byte for byte or the script is not executable.
func Check(directory string, files []File) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return fmt.Errorf("%w: %s is missing; run golib skill generate", ErrStale, directory)
	}
	defer func() { _ = root.Close() }()
	var stale []string
	for _, file := range files {
		target := filepath.FromSlash(file.Path)
		content, err := root.ReadFile(target)
		if err != nil || !bytes.Equal(content, file.Content) {
			stale = append(stale, file.Path)
			continue
		}
		info, err := root.Stat(target)
		if err != nil || info.Mode().Perm()&0o111 != file.Mode.Perm()&0o111 {
			stale = append(stale, file.Path)
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("%w: %s; run golib skill generate", ErrStale, strings.Join(stale, ", "))
	}
	return nil
}
