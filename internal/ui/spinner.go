package ui

import (
	"fmt"
	"os"
	"sync"
	"time"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spinner displays an animated spinner with a message on stderr.
type Spinner struct {
	msg  string
	stop chan struct{}
	done sync.WaitGroup
}

// StartSpinner begins showing a spinner with the given message.
func StartSpinner(msg string) *Spinner {
	s := &Spinner{
		msg:  msg,
		stop: make(chan struct{}),
	}
	s.done.Add(1)
	go s.run()
	return s
}

func (s *Spinner) run() {
	defer s.done.Done()
	i := 0
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-s.stop:
			// Clear the spinner line.
			fmt.Fprintf(os.Stderr, "\r\033[K")
			return
		case <-ticker.C:
			frame := spinnerFrames[i%len(spinnerFrames)]
			fmt.Fprintf(os.Stderr, "\r\033[K\033[33m%s\033[0m %s", frame, s.msg)
			i++
		}
	}
}

// Stop stops the spinner and prints a completion message.
func (s *Spinner) Stop(doneMsg string) {
	close(s.stop)
	s.done.Wait()
	if doneMsg != "" {
		fmt.Fprintf(os.Stderr, "\033[32m✓\033[0m %s\n", doneMsg)
	}
}

// StopFail stops the spinner and prints a failure message.
func (s *Spinner) StopFail(failMsg string) {
	close(s.stop)
	s.done.Wait()
	if failMsg != "" {
		fmt.Fprintf(os.Stderr, "\033[31m✗\033[0m %s\n", failMsg)
	}
}

// LogStep prints a completed step (for non-interactive mode).
func LogStep(msg string) {
	fmt.Fprintf(os.Stderr, "\033[32m✓\033[0m %s\n", msg)
}

// LogInfo prints an info line.
func LogInfo(msg string) {
	fmt.Fprintf(os.Stderr, "  %s\n", msg)
}

// LogWarn prints a warning line.
func LogWarn(msg string) {
	fmt.Fprintf(os.Stderr, "\033[33m!\033[0m %s\n", msg)
}
