package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/0xc0de1ab/muhan/internal/migrate/bundle"
	"github.com/0xc0de1ab/muhan/internal/persist/jsonstore"
)

func main() {
	root := flag.String("root", ".", "legacy Muhan data root")
	out := flag.String("out", "", "bundle manifest output path; stdout when empty")
	flag.Parse()

	manifest, err := bundle.Build(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "muhan-bundle: %v\n", err)
		os.Exit(2)
	}

	if err := writeBundle(manifest, *out); err != nil {
		fmt.Fprintf(os.Stderr, "muhan-bundle: %v\n", err)
		os.Exit(2)
	}
}

func writeBundle(manifest bundle.Bundle, out string) error {
	if out == "" {
		return bundle.EncodeJSON(os.Stdout, manifest)
	}

	var buf bytes.Buffer
	if err := bundle.EncodeJSON(&buf, manifest); err != nil {
		return err
	}
	return jsonstore.WriteBytes(out, buf.Bytes())
}
