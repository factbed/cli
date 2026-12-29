package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain runs the program itself in the process that TestStopped starts.
func TestMain(m *testing.M) {
	if os.Getenv("FACTBED_TEST_MAIN") != "" {
		main()
	}
	os.Exit(m.Run())
}

func TestStopped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't send a signal to one process")
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			asked := make(chan struct{}, 1)
			api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				asked <- struct{}{}
				<-r.Context().Done()
			}))
			defer api.Close()

			var stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), os.Args[0], "docs", "--json")
			cmd.Env = append(os.Environ(), "FACTBED_TEST_MAIN=1", "FACTBED_KEY=fb_live_x", "FACTBED_API_URL="+api.URL)
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			// A program that doesn't stop fails the test instead of hanging it
			defer time.AfterFunc(20*time.Second, func() { cmd.Process.Kill() }).Stop()
			ended := make(chan struct{})
			go func() { cmd.Wait(); close(ended) }()
			select {
			case <-asked:
			case <-ended:
				t.Fatalf("it ended before it called the API: %v, %s", cmd.ProcessState, stderr.String())
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			<-ended
			if code := cmd.ProcessState.ExitCode(); code != 1 || !strings.Contains(stderr.String(), `"code": "interrupted"`) {
				t.Errorf("got %v and %q, want exit code 1 and the interrupted error", cmd.ProcessState, stderr.String())
			}
		})
	}
}
