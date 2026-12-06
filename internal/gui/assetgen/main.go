// Command assetgen builds the checked-in assets for the local GUI.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

func main() {
	check := flag.Bool("check", false, "verify the checked-in outputs without rewriting them")
	flag.Parse()
	log.SetFlags(0)
	if err := buildAssets(*check); err != nil {
		log.Fatal(err)
	}
}

func buildAssets(check bool) error {
	static := filepath.Join("..", "static")
	type generatedAsset struct {
		name string
		data []byte
	}
	var outputs []generatedAsset
	for _, input := range []struct {
		name   string
		output string
		loader api.Loader
	}{
		{"app.js", "app.min.js", api.LoaderJS},
		{"styles.css", "styles.min.css", api.LoaderCSS},
	} {
		source, err := os.ReadFile(filepath.Join(static, input.name))
		if err != nil {
			return err
		}
		result := api.Transform(strings.ReplaceAll(string(source), "\r\n", "\n"), api.TransformOptions{
			Sourcefile:        input.name,
			Loader:            input.loader,
			Target:            api.ES2020,
			MinifyWhitespace:  true,
			MinifyIdentifiers: true,
			MinifySyntax:      true,
			LegalComments:     api.LegalCommentsInline,
		})
		for _, message := range api.FormatMessages(result.Warnings, api.FormatMessagesOptions{Kind: api.WarningMessage}) {
			fmt.Fprint(os.Stderr, message)
		}
		if len(result.Errors) != 0 {
			messages := api.FormatMessages(result.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage})
			return errors.New(strings.TrimSpace(strings.Join(messages, "")))
		}
		outputs = append(outputs, generatedAsset{input.output, result.Code})
	}
	terrain, err := renderTerrain()
	if err != nil {
		return err
	}
	outputs = append(outputs, generatedAsset{"terrain.svg", terrain})
	for _, output := range outputs {
		path := filepath.Join(static, output.name)
		if check {
			checkedIn, err := os.ReadFile(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err != nil || !bytes.Equal(checkedIn, output.data) {
				return fmt.Errorf("%s is missing or out of date. Run go generate ./internal/gui from the repository root", path)
			}
		} else if err := os.WriteFile(path, output.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
