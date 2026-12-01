// Command docs generates the parts of the provider docs that come from the Balena model. "docs examples" writes the
// Terraform examples before tfplugindocs runs. "docs subcategories" sets the sidebar group of each page that
// tfplugindocs wrote.
package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

func main() {
	err := run(os.Args[1:])
	if err != nil {
		slog.With("error", err).Error("generating the docs failed")
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: docs examples|subcategories")
	}
	m, err := model.Load()
	if err != nil {
		return err
	}
	switch args[0] {
	case "examples":
		return writeExamples("examples", m)
	case "subcategories":
		return setSubcategories("docs", m)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
