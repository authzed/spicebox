//go:build mage

package main

import (
	"os"
	"path/filepath"

	"github.com/magefile/mage/mg"
)

type Lint mg.Namespace

// All runs all linters.
func (l Lint) All() error {
	mg.Deps(l.Gofumpt, l.Golangcilint)
	return nil
}

// Gofumpt checks formatting with gofumpt.
func (Lint) Gofumpt() error {
	return RunSh("gofumpt", WithV(), WithArgs("-l", "-d", "."))()
}

// Golangcilint runs golangci-lint.
func (Lint) Golangcilint() error {
	return RunSh(golangciLintBin(), WithV(), WithArgs("run", "--config=.golangci.yaml", "./..."))()
}

// golangciLintBin returns the golangci-lint binary, preferring the GOPATH version
// (which supports newer Go versions) over the system-installed one.
func golangciLintBin() string {
	if home, err := os.UserHomeDir(); err == nil {
		gopath := os.Getenv("GOPATH")
		if gopath == "" {
			gopath = filepath.Join(home, "go")
		}
		candidate := filepath.Join(gopath, "bin", "golangci-lint")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "golangci-lint"
}
