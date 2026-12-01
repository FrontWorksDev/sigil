package app

import (
	"reflect"
	"testing"
)

func TestLs(t *testing.T) {
	e := newEnv(t)
	e.cwd = "/"
	if code := e.run("ls"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	got := e.runner.find("docker ps")
	want := []string{"ps", "-a", "--filter", "label=sigil.project",
		"--format", "table {{.Names}}\t{{.Status}}\t{{.Label \"sigil.project\"}}"}
	if len(got) != 1 || !reflect.DeepEqual(got[0].args, want) {
		t.Errorf("calls = %v", e.runner.calls)
	}
}
