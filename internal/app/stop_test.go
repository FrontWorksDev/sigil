package app

import (
	"errors"
	"strings"
	"testing"
)

func TestStopRemovesContainer(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	rms := e.runner.find("docker rm -f sigil-proj-")
	if len(rms) != 1 {
		t.Errorf("rm calls = %v", e.runner.calls)
	}
	if len(e.execs) != 0 {
		t.Errorf("Exec を呼んだ: %v", e.execs)
	}
}

func TestStopMissingContainer(t *testing.T) {
	e := newEnv(t)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker rm")) != 0 {
		t.Error("ないコンテナを消そうとした")
	}
	if !strings.Contains(e.stderr.String(), "はありません") {
		t.Errorf("stderr = %q", e.stderr.String())
	}
}

// sigil stop はボリュームを消さず、残っていることと消し方を知らせる（設計書 21 章）。
func TestStopKeepsVolumes(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker volume ls", e.name()+"-cache\n", nil)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if len(e.runner.find("docker volume rm")) != 0 {
		t.Error("sigil stop でボリュームを消した")
	}
	if !strings.Contains(e.stderr.String(), "領域の残響は残しています。消すときは sigil purge") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestStopNoVolumesNoHint(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if strings.Contains(e.stderr.String(), "残響") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// コンテナがなくても、ボリュームが残っていれば知らせる。
func TestStopMissingContainerWithVolumes(t *testing.T) {
	e := newEnv(t)
	e.runner.on("docker volume ls", e.name()+"-go\n", nil)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := e.stderr.String()
	if !strings.Contains(out, "はありません") || !strings.Contains(out, "sigil purge") {
		t.Errorf("stderr = %s", out)
	}
}

// ボリュームを確かめられなくても、コンテナは消せているので成功のまま、案内も出さない。
func TestStopVolumeCheckFailureIsQuiet(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker volume ls", "", errors.New("exit status 1"))
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if strings.Contains(e.stderr.String(), "残響") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// ラベルの違うボリュームしかなければ、purge で消せないので案内しない。
func TestStopForeignVolumeNoHint(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker volume ls", e.name()+"-cache\n", nil)
	e.runner.on("docker volume inspect", labelsJSON("/other"), nil)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if strings.Contains(e.stderr.String(), "残響") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestStopRemoveFailure(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker rm -f", "", errors.New("exit status 1"))
	if code := e.run("stop"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "領域を解除できませんでした") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// Neovim のボリュームだけが残っていても、sigil stop は案内を出す（設計書 23 章）。
func TestStopHintsNvimOnly(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.volume(e.name()+"-nvim-state", e.proj)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if !strings.Contains(e.stderr.String(), "sigil purge") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}
