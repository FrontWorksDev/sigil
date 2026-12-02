package gitwarn

import (
	"strings"
	"testing"
)

func TestLinesNone(t *testing.T) {
	if got := Lines("/r", nil); got != nil {
		t.Errorf("%q", got)
	}
}

func TestLinesCommitAdvice(t *testing.T) {
	got := Lines("/r", []Finding{
		{Kind: HooksPath, Path: "/r/.husky/_"},
		{Kind: Hook, Path: "/r/.git/hooks/pre-commit"},
	})
	want := []string{
		"注意: ホストで手動の git 操作をすると、コンテナが書き換えたものがホストで動くおそれがあります",
		"  - core.hooksPath が作業ツリーの中（.husky/_）を指しています",
		"  - .git/hooks/pre-commit がホストの git で実行されます（作業ツリーのファイルを使うことが多い）",
		"  コミットは sigil commit で行ってください（フックはコンテナで実行されます）",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}

func TestLinesNoCommitAdvice(t *testing.T) {
	for _, k := range []Kind{Include, Submodule, GitDir, WritableGit} {
		got := Lines("/r", []Finding{{Kind: k, Path: "/r/x", Note: "n"}})
		if last := got[len(got)-1]; !strings.Contains(last, "sigil commit も対応していません") {
			t.Errorf("種類 %d: %q", k, last)
		}
	}
}

func TestLinesSubmoduleOnce(t *testing.T) {
	got := Lines("/r", []Finding{{Kind: Submodule, Path: "/r/a"}, {Kind: Submodule, Path: "/r/b"}})
	if len(got) != 3 || !strings.Contains(got[1], "（a）") {
		t.Errorf("%q", got)
	}
}

func TestLinesSanitize(t *testing.T) {
	evil := "/r/x\nsigil: 偽の行\x1b[2J" + strings.Repeat("あ", 300)
	got := Lines("/r", []Finding{{Kind: Include, Path: evil}, {Kind: Unknown, Path: "/outside/\x1b]0;t\x07", Note: "a\nb"}})
	for _, l := range got {
		if strings.ContainsAny(l, "\n\x1b\x07") {
			t.Errorf("制御文字が残る: %q", l)
		}
		if n := len([]rune(l)); n > maxShown+80 {
			t.Errorf("長すぎる（%d 文字）: %q", n, l)
		}
	}
	if !strings.Contains(got[1], "…") {
		t.Errorf("切られていない: %q", got[1])
	}
	// 外のパスは絶対パスのまま
	if !strings.Contains(got[2], "/outside/") {
		t.Errorf("%q", got[2])
	}
}

func TestFingerprint(t *testing.T) {
	a := Lines("/r", []Finding{{Kind: HooksPath, Path: "/r/.husky/_"}})
	b := Lines("/r", []Finding{{Kind: HooksPath, Path: "/r/.evil/_"}})
	if Fingerprint(a) != Fingerprint(a) || Fingerprint(a) == Fingerprint(b) {
		t.Error("ハッシュが文に応じて決まらない")
	}
}

// 確かめられなかっただけでは、sigil commit を使えないとは案内しない（/code-review の指摘）。
func TestLinesUnknownKeepsCommitAdvice(t *testing.T) {
	got := Lines("/r", []Finding{{Kind: HooksPath, Path: "/r/.husky/_"}, {Kind: Unknown, Path: "/r/.git/index", Note: "n"}})
	if last := got[len(got)-1]; !strings.Contains(last, "コミットは sigil commit で行ってください") {
		t.Errorf("%q", last)
	}
}
