package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/gitcommit"
)

// ---- sigil commit の署名（commit-tree は commit.gpgSign を読まないので、sigil が -S を付ける）----

const signNotice = "1Password などの承認の画面が出たら"

// useFakeGPG は、リポジトリの設定で署名を求め、偽の gpg を使わせる。ok でなければ、
// 1Password で承認を拒んだときのように失敗する。
func (c *commitEnv) useFakeGPG(ok bool) {
	c.t.Helper()
	script := "#!/bin/sh\necho 'denied by user' >&2\nexit 1\n"
	if ok {
		script = "#!/bin/sh\ncat >/dev/null\necho '[GNUPG:] SIG_CREATED D 1 8 00 0 0' >&2\n" +
			"printf '%s\\n' '-----BEGIN PGP SIGNATURE-----' '' 'ZmFrZQ==' '-----END PGP SIGNATURE-----'\n"
	}
	p := filepath.Join(c.t.TempDir(), "fake-gpg")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		c.t.Fatal(err)
	}
	c.git("config", "commit.gpgSign", "true")
	c.git("config", "gpg.format", "openpgp")
	c.git("config", "gpg.program", p)
}

// commitTreeSigned は、commit-tree を 1 回だけ呼び、そのときに -S を付けたかを返す。
func (c *commitEnv) commitTreeSigned() bool {
	c.t.Helper()
	calls := c.cmd.find("git", "commit-tree")
	if len(calls) != 1 {
		c.t.Fatalf("commit-tree を %d 回呼んだ", len(calls))
	}
	for _, a := range calls[0].args {
		if a == "-S" || strings.HasPrefix(a, "-S") || strings.HasPrefix(a, "--gpg-sign") {
			if a != "-S" {
				c.t.Errorf("鍵を指定している: %q", a)
			}
			return true
		}
	}
	return false
}

func TestCommitSignsWhenGpgSign(t *testing.T) {
	c := newCommitEnv(t)
	c.useFakeGPG(true)
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if !c.commitTreeSigned() {
		t.Error("commit-tree に -S を付けていない")
	}
	if !strings.Contains(c.git("cat-file", "commit", "HEAD"), "\ngpgsig ") {
		t.Error("コミットに署名がない")
	}
	if !strings.Contains(c.stderr.String(), signNotice) {
		t.Errorf("承認の画面の案内がない: %s", c.stderr.String())
	}
}

// SIGIL_PLAIN でも、承認の画面の案内は出す（演出ではなく、止まって見えないための知らせ）。
func TestCommitSignNoticePlain(t *testing.T) {
	c := newCommitEnv(t)
	c.vars["SIGIL_PLAIN"] = "1"
	c.useFakeGPG(true)
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if !strings.Contains(c.stderr.String(), signNotice) {
		t.Errorf("承認の画面の案内がない: %s", c.stderr.String())
	}
}

func TestCommitNoSignWhenGpgSignOff(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string // 空なら設定しない
	}{{"false", "false"}, {"unset", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCommitEnv(t)
			c.git("config", "--unset", "commit.gpgSign")
			if tc.value != "" {
				c.git("config", "commit.gpgSign", tc.value)
			}
			c.write("a.txt", "two\n")
			c.write(gitcommit.MessageFile, "fix: a\n")
			c.tty = "y\n"
			if code := c.run("commit"); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
			}
			if c.commitTreeSigned() {
				t.Error("commit-tree に -S を付けた")
			}
			if strings.Contains(c.git("cat-file", "commit", "HEAD"), "\ngpgsig ") {
				t.Error("コミットに署名がある")
			}
			if strings.Contains(c.stderr.String(), signNotice) {
				t.Error("署名しないのに承認の画面の案内を出した")
			}
		})
	}
}

// 署名に失敗したら（承認を拒んだ、時間切れなど）、ブランチを動かさず、push もしない。
func TestCommitSignFailureStops(t *testing.T) {
	c := newCommitEnv(t)
	bare := c.withUpstream()
	old := c.head()
	c.useFakeGPG(false)
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\ny\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if !c.commitTreeSigned() {
		t.Error("commit-tree に -S を付けていない")
	}
	if got := c.head(); got != old {
		t.Errorf("ブランチが動きました: %s", got)
	}
	if got := bareHead(t, bare); got != old {
		t.Errorf("push されました: %s", got)
	}
	if n := len(c.cmd.find("git", " push")); n != 0 {
		t.Errorf("push を %d 回呼んだ", n)
	}
	if _, err := os.Stat(c.msgFile()); err != nil {
		t.Errorf("銘のファイルが消えた: %v", err)
	}
	se := c.stderr.String()
	for _, want := range []string{"gpg failed to sign", "denied by user", "署名できなかった", "刻印は果たされませんでした"} {
		if !strings.Contains(se, want) {
			t.Errorf("標準エラーに %q がない: %s", want, se)
		}
	}
	if strings.Contains(se, "刻印しました") || strings.Contains(se, "push 先の確認") {
		t.Errorf("失敗したのに先へ進んだ: %s", se)
	}
}
