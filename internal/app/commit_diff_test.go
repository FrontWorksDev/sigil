package app

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/gitcommit"
)

func TestCommitDiffThenYes(t *testing.T) {
	c := newCommitEnv(t)
	c.write("a.txt", "one\nx\x1b[31mred\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "d\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.pages) != 1 {
		t.Fatalf("ページャーの呼び出し = %d", len(c.pages))
	}
	if strings.Contains(c.pages[0], "\x1b") {
		t.Errorf("生の ESC が残っている: %q", c.pages[0])
	}
	if !strings.Contains(c.pages[0], "x^[[31mred") {
		t.Errorf("差分 = %q", c.pages[0])
	}
	if strings.Count(c.stderr.String(), "刻印の儀") != 2 {
		t.Error("差分のあと、画面を出し直していない")
	}
	if got := c.git("show", "HEAD:a.txt"); got != "one\nx\x1b[31mred\n" {
		t.Errorf("HEAD:a.txt = %q", got)
	}
}

// withDelta は、ホストに delta がある状態にする（LookPath が絶対パスを返す）。
func (c *commitEnv) withDelta() {
	lp := c.d.LookPath
	c.d.LookPath = func(name string) (string, error) {
		if name == "delta" {
			return "/opt/test/bin/delta", nil
		}
		return lp(name)
	}
}

func TestCommitDiffUsesDelta(t *testing.T) {
	c := newCommitEnv(t)
	c.fancy()
	c.withDelta()
	c.cmd.delta = func(stdin string, stdout io.Writer) error {
		io.WriteString(stdout, "\x1b[32mDELTA OUTPUT\x1b[0m\n")
		return nil
	}
	c.write("a.txt", "one\nx\x1b]8;;file:///evil.command\x07red\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "d\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	calls := c.cmd.find("/opt/test/bin/delta", "")
	if len(calls) != 1 {
		t.Fatalf("delta の呼び出し = %d", len(calls))
	}
	if got, want := strings.Join(calls[0].args, " "), "--no-gitconfig --paging=never --line-numbers"; got != want {
		t.Errorf("delta の引数 = %q, want %q", got, want)
	}
	if !c.cmd.deltaEnvEmptyFeatures {
		t.Error("delta の Env に DELTA_FEATURES= がない")
	}
	if strings.Contains(calls[0].stdin, "\x1b") || strings.Contains(calls[0].stdin, "\x07") {
		t.Errorf("delta に生の制御文字を渡した: %q", calls[0].stdin)
	}
	if !strings.Contains(calls[0].stdin, "x^[]8;;file:///evil.command^Gred") {
		t.Errorf("delta への入力 = %q", calls[0].stdin)
	}
	if len(c.pages) != 1 || c.pages[0] != "\x1b[32mDELTA OUTPUT\x1b[0m\n" {
		t.Errorf("ページャーへ渡したもの = %q", c.pages)
	}
}

func TestCommitDiffWithoutDeltaUsesBuiltin(t *testing.T) {
	c := newCommitEnv(t)
	c.fancy() // delta はない（LookPath が見つけない）
	c.write("a.txt", "one\nx\x1b[31mred\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "d\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.pages) != 1 || !strings.Contains(c.pages[0], "x^[[31mred") || !strings.Contains(c.pages[0], "\x1b[38;5;") {
		t.Errorf("組み込みの表示になっていない: %q", c.pages)
	}
}

func TestCommitDiffDeltaFailsFallsBack(t *testing.T) {
	c := newCommitEnv(t)
	c.fancy()
	c.withDelta()
	c.cmd.delta = func(string, io.Writer) error { return errors.New("exit status 2\x1b[31m") }
	c.write("a.txt", "one\nx\x1b[31mred\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "d\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.pages) != 1 || !strings.Contains(c.pages[0], "x^[[31mred") {
		t.Errorf("組み込みの表示に戻っていない: %q", c.pages)
	}
	se := c.stderr.String()
	if !strings.Contains(se, "sigil: 注意: delta") || !strings.Contains(se, "exit status 2^[[31m") {
		t.Errorf("注意の行がない: %q", se)
	}
}

func TestCommitDiffPlainModesSkipDelta(t *testing.T) {
	for _, mode := range []string{"plain", "mono"} {
		t.Run(mode, func(t *testing.T) {
			c := newCommitEnv(t)
			c.withDelta() // delta を呼んだら cmdFake.delta が nil でエラーになる
			switch mode {
			case "plain":
				c.vars["SIGIL_PLAIN"] = "1"
				c.fancy()
			case "mono":
				c.vars["NO_COLOR"] = "1"
				c.fancy()
			}
			c.write("a.txt", "one\nx\n")
			c.write(gitcommit.MessageFile, "fix: a\n")
			c.tty = "d\ny\n"
			if code := c.run("commit"); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
			}
			if n := len(c.cmd.find("/opt/test/bin/delta", "")); n != 0 {
				t.Errorf("delta を %d 回呼んだ", n)
			}
			if len(c.pages) != 1 || strings.Contains(c.pages[0], "\x1b") {
				t.Errorf("組み込みの表示になっていない: %q", c.pages)
			}
		})
	}
}

func TestCommitDiffDeltaUnsafeOutputFallsBack(t *testing.T) {
	c := newCommitEnv(t)
	c.fancy()
	c.withDelta()
	c.cmd.delta = func(_ string, stdout io.Writer) error {
		io.WriteString(stdout, "\x1b]8;;file:///x\x07link\x1b]8;;\x07\n")
		return nil
	}
	c.write("a.txt", "one\nx\x1b[31mred\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "d\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.pages) != 1 || strings.Contains(c.pages[0], "]8;;") || !strings.Contains(c.pages[0], "x^[[31mred") {
		t.Errorf("組み込みの表示に戻っていない: %q", c.pages)
	}
	if !strings.Contains(c.stderr.String(), "sigil: 注意: delta の出力に想定外の制御シーケンス") {
		t.Errorf("注意の行がない: %q", c.stderr.String())
	}
}

func TestCommitDiffDeltaSGRAndELAccepted(t *testing.T) {
	c := newCommitEnv(t)
	c.fancy()
	c.withDelta()
	want := "\x1b[0K\x1b[1;32m+x\x1b[0m\x1b[K\n"
	c.cmd.delta = func(_ string, stdout io.Writer) error {
		io.WriteString(stdout, want)
		return nil
	}
	c.write("a.txt", "one\nx\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "d\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.pages) != 1 || c.pages[0] != want {
		t.Errorf("ページャーへ渡したもの = %q", c.pages)
	}
	if strings.Contains(c.stderr.String(), "想定外") {
		t.Errorf("不要な注意: %q", c.stderr.String())
	}
}

func TestDeltaOutputSafe(t *testing.T) {
	for s, want := range map[string]bool{
		"plain\n\t":           true,
		"\x1b[0K":             true,
		"\x1b[38;5;1mx\x1b[m": true,
		"日本語":                 true,
		"\x1b]8;;u\x07":       false,
		"\x1b":                false,
		"\x1b[":               false,
		"\x1b[2J":             false,
		"a\x07":               false,
		"\u009b31m":           false,
		"\xff":                false,
	} {
		if got := deltaOutputSafe(s); got != want {
			t.Errorf("deltaOutputSafe(%q) = %v, want %v", s, got, want)
		}
	}
}
