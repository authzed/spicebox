//go:build mage

package main

import (
	"context"
	"fmt"

	"github.com/magefile/mage/mg"
)

type Test mg.Namespace

// Unit runs unit tests.
func (Test) Unit() error {
	return goTest(context.Background(), "./...")
}

// UnitCover runs unit tests with coverage.
func (Test) UnitCover() error {
	return goTest(context.Background(), "./...", coverageFlags...)
}

// Integration builds and runs bwrap integration tests in Docker.
func (Test) Integration() error {
	const image = "spicebox-bwrap-test"
	const dockerfile = "internal/sandbox/Dockerfile.test"

	fmt.Println("Building Docker image for bwrap integration tests...")
	if err := RunSh("docker", WithV(), WithArgs("build", "-f", dockerfile, "-t", image, "."))(); err != nil {
		return err
	}

	fmt.Println("Running bwrap integration tests...")
	return RunSh("docker", WithV(), WithArgs("run", "--rm", "--privileged", image))()
}
