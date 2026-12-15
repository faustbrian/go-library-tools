package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/faustbrian/go-library-tools/v2/internal/skill"
)

const skillUsage = "usage: golib skill <generate|check> --catalog <file> --output <directory>"

// executeSkill renders the using-golib skill from a consumer catalog and
// either writes it or byte-checks a checked-in copy.
func executeSkill(args []string, workingDirectory string, stdout, stderr io.Writer) int {
	if len(args) != 5 || (args[0] != "generate" && args[0] != "check") ||
		args[1] != "--catalog" || args[2] == "" || args[3] != "--output" || args[4] == "" {
		return usage(stderr, skillUsage)
	}
	resolve := func(path string) string {
		if filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(workingDirectory, path)
	}
	catalog, err := readBounded(resolve(args[2]), skill.MaxCatalogBytes)
	if err != nil {
		return failure(stderr, err)
	}
	files, err := skill.Render(catalog)
	if err != nil {
		return failure(stderr, err)
	}
	output := resolve(args[4])
	if args[0] == "check" {
		if err := skill.Check(output, files); err != nil {
			return failure(stderr, err)
		}
		_, _ = fmt.Fprintf(stdout, "%s skill matches the catalog\n", skill.Name)
		return 0
	}
	if err := skill.Write(output, files); err != nil {
		return failure(stderr, err)
	}
	_, _ = fmt.Fprintf(stdout, "%s skill written to %s\n", skill.Name, args[4])
	return 0
}

func readBounded(path string, maximum int64) ([]byte, error) {
	file, err := os.Open(path) // #nosec G304 -- the operator names the catalog file to read.
	if err != nil {
		return nil, fmt.Errorf("open catalog: %w", err)
	}
	defer func() { _ = file.Close() }()
	content, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, fmt.Errorf("read catalog: %w", err)
	}
	if int64(len(content)) > maximum {
		return nil, fmt.Errorf("read catalog: exceeds %d bytes", maximum)
	}
	return content, nil
}
