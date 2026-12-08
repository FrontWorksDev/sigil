package gitcommit

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGPG は、gpg.program に指定する偽の gpg を置く。ok なら git が受け付ける形の署名を返し、
// そうでなければ 1Password で承認を拒んだときのように失敗する。1Password も本物の gpg も使わない。
func fakeGPG(t *testing.T, ok bool) string {
	t.Helper()
	script := "#!/bin/sh\necho 'denied by user' >&2\nexit 1\n"
	if ok {
		script = "#!/bin/sh\ncat >/dev/null\necho '[GNUPG:] SIG_CREATED D 1 8 00 0 0' >&2\n" +
			"printf '%s\\n' '-----BEGIN PGP SIGNATURE-----' '' 'ZmFrZQ==' '-----END PGP SIGNATURE-----'\n"
	}
	p := filepath.Join(t.TempDir(), "fake-gpg")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// useFakeGPG は、リポジトリの設定で署名を求め、偽の gpg を使わせる（利用者の ~/.gitconfig の代わり）。
func useFakeGPG(t *testing.T, g Git, ok bool) {
	t.Helper()
	gitOut(t, g, "config", "commit.gpgSign", "true")
	gitOut(t, g, "config", "gpg.format", "openpgp")
	gitOut(t, g, "config", "gpg.program", fakeGPG(t, ok))
}

func TestSignEnabled(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string // 空なら設定しない
		want  bool
	}{
		{"unset", "", false},
		{"true", "true", true},
		{"yes", "yes", true},
		{"false", "false", false},
		{"off", "off", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, g := newRepo(t)
			gitOut(t, g, "config", "--unset", "commit.gpgSign")
			if tc.value != "" {
				gitOut(t, g, "config", "commit.gpgSign", tc.value)
			}
			got, err := SignEnabled(g)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("SignEnabled = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSignEnabledInvalid(t *testing.T) {
	_, g := newRepo(t)
	gitOut(t, g, "config", "commit.gpgSign", "maybe")
	if _, err := SignEnabled(g); err == nil {
		t.Error("真偽値でない値がエラーにならない")
	}
}

func TestSealSigns(t *testing.T) {
	_, g, r, s := sealSetup(t, nil, func(root string) { write(t, root, "a.txt", "two\n") })
	useFakeGPG(t, g, true)
	c, err := Seal(g, r, s, "msg", nil, true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if raw := gitOut(t, g, "cat-file", "commit", c); !strings.Contains(raw, "\ngpgsig -----BEGIN PGP SIGNATURE-----") {
		t.Errorf("署名がない:\n%s", raw)
	}
}

// sign が false なら、commit.gpgSign が true でも署名しない（読むのは呼び出し側の役目）。
func TestSealNoSign(t *testing.T) {
	_, g, r, s := sealSetup(t, nil, func(root string) { write(t, root, "a.txt", "two\n") })
	useFakeGPG(t, g, false)
	c, err := Seal(g, r, s, "msg", nil, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if raw := gitOut(t, g, "cat-file", "commit", c); strings.Contains(raw, "gpgsig") {
		t.Errorf("署名がある:\n%s", raw)
	}
}

func TestSealSignFailureKeepsBranch(t *testing.T) {
	root, g, r, s := sealSetup(t, nil, func(root string) { write(t, root, "a.txt", "two\n") })
	useFakeGPG(t, g, false)
	before := strings.TrimSpace(gitOut(t, g, "rev-parse", "HEAD"))
	idx, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	var w strings.Builder
	c, err := Seal(g, r, s, "msg", nil, true, &w)
	if !errors.Is(err, ErrSign) || c != "" {
		t.Fatalf("c = %q, err = %v, want ErrSign", c, err)
	}
	if !strings.Contains(w.String(), "gpg failed to sign") {
		t.Errorf("git の標準エラーが流れていない: %q", w.String())
	}
	if got := strings.TrimSpace(gitOut(t, g, "rev-parse", "HEAD")); got != before {
		t.Errorf("ブランチが動きました: %s", got)
	}
	after, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	if string(idx) != string(after) {
		t.Error("本物の index が変わりました")
	}
}
