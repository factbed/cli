package cli

import (
	"bytes"
	"context"
	"testing"
)

func TestVersion(t *testing.T) {
	var out, errs bytes.Buffer
	code := Run(context.Background(), []string{"--version"}, Env{Version: "1.2.3", Stdout: &out, Stderr: &errs})
	if code != exitOK || out.String() != "factbed 1.2.3\n" || errs.Len() > 0 {
		t.Errorf("got %d, %q, %q", code, out.String(), errs.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errs bytes.Buffer
	code := Run(context.Background(), []string{"nope"}, Env{Stdout: &out, Stderr: &errs})
	if code != exitUsage || out.Len() > 0 || errs.Len() == 0 {
		t.Errorf("got %d, %q, %q", code, out.String(), errs.String())
	}
}
