//go:build mage

package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"
)

var coverageFlags = []string{"-coverpkg=./...", "-covermode=atomic", "-coverprofile=coverage.txt"}

func goTest(ctx context.Context, path string, args ...string) error {
	testArgs := []string{
		"test",
		"-failfast",
		"-count=1",
		"-race",
		"-timeout=10m",
	}
	testArgs = append(testArgs, args...)
	testArgs = append(testArgs, path)
	return RunSh(goCmdForTests(), WithV(), WithArgs(testArgs...))()
}

func goCmdForTests() string {
	if hasBinary("richgo") {
		return "richgo"
	}
	return "go"
}

func hasBinary(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

type runOptions struct {
	cmd            string
	args           []string
	dir            string
	env            map[string]string
	stderr, stdout io.Writer
}

type RunOpt func(*runOptions)

func WithV() RunOpt {
	return func(o *runOptions) {
		o.stdout = os.Stdout
		o.stderr = os.Stderr
	}
}

func WithDir(dir string) RunOpt {
	return func(o *runOptions) {
		o.dir = dir
	}
}

func WithArgs(args ...string) RunOpt {
	return func(o *runOptions) {
		o.args = append(o.args, args...)
	}
}

func WithEnv(env map[string]string) RunOpt {
	return func(o *runOptions) {
		if o.env == nil {
			o.env = make(map[string]string)
		}
		for k, v := range env {
			o.env[k] = v
		}
	}
}

func RunSh(cmd string, options ...RunOpt) func(args ...string) error {
	run := ExecSh(cmd, options...)
	return func(args ...string) error {
		_, err := run(args...)
		return err
	}
}

func ExecSh(cmd string, options ...RunOpt) func(args ...string) (bool, error) {
	opts := runOptions{cmd: cmd}
	for _, o := range options {
		o(&opts)
	}

	if opts.stdout == nil && mg.Verbose() {
		opts.stdout = os.Stdout
	}

	return func(args ...string) (bool, error) {
		expand := func(s string) string {
			if v, ok := opts.env[s]; ok {
				return v
			}
			return os.Getenv(s)
		}
		cmd = os.Expand(cmd, expand)
		finalArgs := append(opts.args, args...)
		for i := range finalArgs {
			finalArgs[i] = os.Expand(finalArgs[i], expand)
		}

		c := exec.Command(cmd, finalArgs...)
		c.Env = os.Environ()
		for k, v := range opts.env {
			c.Env = append(c.Env, k+"="+v)
		}
		c.Dir = opts.dir
		c.Stderr = opts.stderr
		c.Stdout = opts.stdout
		c.Stdin = os.Stdin

		if mg.Verbose() {
			var quoted []string
			for _, a := range finalArgs {
				quoted = append(quoted, fmt.Sprintf("%q", a))
			}
			log.Println("exec:", cmd, strings.Join(quoted, " "))
		}

		err := c.Run()
		ran := sh.CmdRan(err)
		code := sh.ExitStatus(err)
		if err == nil {
			return true, nil
		}
		if ran {
			return true, mg.Fatalf(code, `running "%s %s" failed with exit code %d`, cmd, strings.Join(args, " "), code)
		}
		return false, fmt.Errorf(`failed to run "%s %s: %v"`, cmd, strings.Join(args, " "), err)
	}
}
