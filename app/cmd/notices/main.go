// Command notices prints the licence of every open source library inside vowtro. Their authors ask that it comes along.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var licence = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|copyright|third[-_]?party)[^/]*$`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func run() error {
	list := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/vowtro")
	list.Stderr = os.Stderr
	out, err := list.Output()
	if err != nil {
		return err
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	modules := strings.Split(strings.TrimSpace(string(out)), "\n")
	slices.Sort(modules)
	modules = append([]string{"Go\t" + runtime.Version() + "\t" + strings.TrimSpace(string(root))}, slices.Compact(modules)...)
	for _, m := range modules {
		p := strings.Split(m, "\t")
		if len(p) != 3 {
			continue
		}
		files, err := os.ReadDir(p[2])
		if err != nil {
			return err
		}
		found := false
		for _, f := range files {
			if f.IsDir() || !licence.MatchString(f.Name()) || strings.HasSuffix(f.Name(), ".go") {
				continue
			}
			text, err := os.ReadFile(filepath.Join(p[2], f.Name()))
			if err != nil {
				return err
			}
			if !found {
				source := "https://pkg.go.dev/" + p[0] + "@" + p[1]
				if p[0] == "Go" {
					source = "https://go.dev"
				}
				fmt.Printf("\n%s\n%s %s\nSource: %s\n\n", strings.Repeat("=", 80), p[0], p[1], source)
			}
			found = true
			fmt.Println(strings.TrimSpace(string(text)))
		}
		if !found {
			return fmt.Errorf("%s has no licence file; look at it before you ship it", p[0])
		}
	}
	return nil
}
