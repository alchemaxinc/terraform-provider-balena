// Command modelcompat decides what a new model dump means for a release. It writes the title and body of the model
// pull request to $GITHUB_OUTPUT, and raises the schema version of the new model when its entities changed.
//
// A change of the API version is a major release, and waits for a person. Any other change of the entities is a
// minor release. Balena also breaks the API inside one version, but those breaks come from its server, so a major
// release of the provider would protect nobody from them.
package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

const (
	// TITLE is the title of a model pull request that auto-merges.
	TITLE = "feat: update the Balena API model"
	// MAJOR_TITLE is the title of a model pull request that changes the API version, which waits for a person.
	MAJOR_TITLE = "feat!: update the Balena API model"
)

var schemaVersionLine = regexp.MustCompile(`(?m)^  "schemaVersion": [0-9]+,$`)

type options struct {
	oldPath, newPath, overlayPath, reportPath, runURL, outputPath string
}

func main() {
	if err := cli(os.Args[1:]); err != nil {
		slog.With("error", err).Error("model compatibility check failed")
		os.Exit(1)
	}
}

func cli(args []string) error {
	var o options
	flags := flag.NewFlagSet("modelcompat", flag.ContinueOnError)
	flags.StringVar(&o.oldPath, "old", "", "path to the model on main")
	flags.StringVar(&o.newPath, "new", "", "path to the new model, whose schema version is raised in place")
	flags.StringVar(&o.overlayPath, "overlay", "", "path to the overlay")
	flags.StringVar(&o.reportPath, "report", "", "path to the dump report, which may be empty")
	flags.StringVar(&o.runURL, "run-url", "", "URL of the workflow run")
	flags.StringVar(&o.outputPath, "github-output", "", "path of $GITHUB_OUTPUT")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if o.oldPath == "" || o.newPath == "" || o.overlayPath == "" || o.outputPath == "" {
		return errors.New("flags -old, -new, -overlay and -github-output are required")
	}
	return run(o)
}

func run(o options) error {
	oldData, err := os.ReadFile(o.oldPath)
	if err != nil {
		return err
	}
	var old model.Model
	if err := json.Unmarshal(oldData, &old); err != nil {
		return fmt.Errorf("decode %s: %w", o.oldPath, err)
	}
	newData, err := os.ReadFile(o.newPath)
	if err != nil {
		return err
	}
	overlay, err := os.ReadFile(o.overlayPath)
	if err != nil {
		return err
	}
	next, _, err := model.Parse(newData, overlay)
	if err != nil {
		return fmt.Errorf("the new model is not valid: %w", err)
	}

	major := old.Source.APIVersion != next.Source.APIVersion
	if !major && reflect.DeepEqual(withoutDocs(old.Entities), withoutDocs(next.Entities)) {
		return writeOutputs(o.outputPath, "", false, "")
	}

	if n := len(schemaVersionLine.FindAllIndex(newData, -1)); n != 1 {
		return fmt.Errorf("%s has %d schemaVersion lines, want 1", o.newPath, n)
	}
	line := `  "schemaVersion": ` + strconv.FormatInt(old.SchemaVersion+1, 10) + ","
	if err := os.WriteFile(o.newPath, schemaVersionLine.ReplaceAll(newData, []byte(line)), 0o644); err != nil {
		return err
	}

	report := ""
	if o.reportPath != "" {
		data, err := os.ReadFile(o.reportPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		report = string(data)
	}
	title := TITLE
	if major {
		title = MAJOR_TITLE
	}
	return writeOutputs(o.outputPath, title, major, body(&old, next, report, o.runURL))
}

// withoutDocs clears the API reference links, so that a new link alone makes no release. The next model change
// brings it.
func withoutDocs(entities []model.Entity) []model.Entity {
	out := slices.Clone(entities)
	for i := range out {
		out[i].DocsURL = ""
	}
	return out
}

func body(old, next *model.Model, report, runURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This updates the Balena API model to balena-sdk `%s`.\n\n", next.Source.Version)
	if old.Source.APIVersion != next.Source.APIVersion {
		fmt.Fprintf(&b, "The API version changes from %s to %s, so this is a major release, and it waits for a person.\n\n",
			old.Source.APIVersion, next.Source.APIVersion)
	}
	for _, line := range changes(old, next) {
		fmt.Fprintf(&b, "- %s\n", line)
	}
	if report = strings.TrimSpace(report); report != "" {
		fmt.Fprintf(&b, "\n<details><summary>Dump report</summary>\n\n%s\n\n</details>\n", report)
	}
	if runURL != "" {
		fmt.Fprintf(&b, "\n[Workflow run](%s)\n", runURL)
	}
	return b.String()
}

// changes lists the entities and fields that were added, removed or changed, matched by their API names. It states
// the sensitivity of each added field, because nobody else decides it.
func changes(old, next *model.Model) []string {
	var out []string
	oldEntities := map[string]model.Entity{}
	for _, e := range old.Entities {
		oldEntities[e.Name] = e
	}
	for _, ne := range next.Entities {
		oe, ok := oldEntities[ne.Name]
		delete(oldEntities, ne.Name)
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("Added entity `%s`", ne.TerraformName))
		case oe.TerraformName != ne.TerraformName || !slices.Equal(oe.Synonyms, ne.Synonyms):
			out = append(out, fmt.Sprintf("Renamed entity `%s` to `%s`", oe.TerraformName, ne.TerraformName))
		}
		oldFields := map[string]model.Field{}
		for _, f := range oe.Fields {
			oldFields[f.APIName] = f
		}
		for _, nf := range ne.Fields {
			of, ok := oldFields[nf.APIName]
			delete(oldFields, nf.APIName)
			where := ne.TerraformName + "." + nf.TerraformName
			switch {
			case !ok && model.IsSensitive(nf, ne.TerraformName, next.Overlay):
				out = append(out, fmt.Sprintf("Added field `%s` (sensitive)", where))
			case !ok:
				out = append(out, fmt.Sprintf("Added field `%s` (not sensitive)", where))
			case !reflect.DeepEqual(of, nf):
				out = append(out, fmt.Sprintf("Changed field `%s`", where))
			}
		}
		for _, of := range oldFields {
			out = append(out, fmt.Sprintf("Removed field `%s.%s`", oe.TerraformName, of.TerraformName))
		}
	}
	for _, oe := range oldEntities {
		out = append(out, fmt.Sprintf("Removed entity `%s`", oe.TerraformName))
	}
	slices.Sort(out)
	return out
}

// writeOutputs appends the step outputs. The body takes a random delimiter, so that no line of it can end the value.
func writeOutputs(path, title string, major bool, body string) error {
	delimiter := "BODY_" + rand.Text()
	text := fmt.Sprintf("title=%s\nmajor=%t\nbody<<%s\n%s\n%s\n", title, major, delimiter, body, delimiter)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
