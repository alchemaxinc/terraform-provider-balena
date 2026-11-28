// Command modelcompat classifies the change between two model dumps and bumps schema versions.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func main() {
	oldPath := flag.String("old", "", "path to the current model JSON")
	newPath := flag.String("new", "", "path to the new model JSON")
	versionsPath := flag.String("versions", "", "path to the schema versions JSON, rewritten in place")
	summaryPath := flag.String("summary", "", "path to write the Markdown summary to")
	flag.Parse()

	if *oldPath == "" || *newPath == "" || *versionsPath == "" || *summaryPath == "" {
		slog.Error("flags -old, -new, -versions and -summary are all required")
		os.Exit(1)
	}

	if err := run(os.Stdout, *oldPath, *newPath, *versionsPath, *summaryPath); err != nil {
		slog.With("error", err).Error("model compatibility check failed")
		os.Exit(1)
	}
}

func run(stdout io.Writer, oldPath, newPath, versionsPath, summaryPath string) error {
	old, err := loadModel(oldPath)
	if err != nil {
		return err
	}
	next, err := loadModel(newPath)
	if err != nil {
		return err
	}
	if err := model.CheckEntityCount(old, next); err != nil {
		return err
	}

	changes, class := model.Compare(old, next)

	versions, err := readVersions(versionsPath)
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(model.BumpVersions(old, next, versions), "", "  ")
	if err != nil {
		return fmt.Errorf("encode versions: %w", err)
	}
	if err := os.WriteFile(versionsPath, append(out, '\n'), 0o644); err != nil {
		return fmt.Errorf("write versions: %w", err)
	}

	if err := os.WriteFile(summaryPath, []byte(summary(changes, class)), 0o644); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}

	_, err = fmt.Fprintln(stdout, class)
	return err
}

func loadModel(path string) (*model.Model, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read model: %w", err)
	}
	m, _, err := model.Parse(data, []byte("{}"), []byte("{}"))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return m, nil
}

func readVersions(path string) (map[string]int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read versions: %w", err)
	}
	var versions map[string]int64
	if err := json.Unmarshal(data, &versions); err != nil {
		return nil, fmt.Errorf("decode versions: %w", err)
	}
	return versions, nil
}

func summary(changes []model.Change, class model.Class) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**Classification:** %s\n\n", class)
	if len(changes) == 0 {
		b.WriteString("No schema changes.\n")
		return b.String()
	}
	for _, breaking := range []bool{true, false} {
		for _, c := range changes {
			if c.Breaking != breaking {
				continue
			}
			label := "additive"
			if breaking {
				label = "breaking"
			}
			name := c.Entity
			if c.Field != "" {
				name += "." + c.Field
			}
			fmt.Fprintf(&b, "- %s: `%s` — %s\n", label, name, c.Description)
		}
	}
	return b.String()
}
