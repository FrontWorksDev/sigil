package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/gitwarn"
	"github.com/FrontWorksDev/sigil/internal/project"
	"github.com/FrontWorksDev/sigil/internal/secret"
)

// warnManualGit は、ホストで手動の git 操作をすると、コンテナが書き換えたものがホストで動く構成を
// 見つけたら、注意を出す（設計書 25 章、issue #20）。止めはしない。
//
//   - コンテナを作るとき（ci.State が Missing）は必ず出す。既存のコンテナに入るときは、見つけたものが
//     前回と違うときだけ出す（入るたびに出ると煩わしいため。利用者の判断）。前回の結果は、コンテナから
//     見えない state のフォルダに記録する。
//   - ただし、コンテナから書ける .git（.git なしで作ったコンテナのあとにできたもの）は、作り直すまで
//     危険が続くので、記録と関係なく毎回出す。
//   - op run から起動し直された側では出さない（起動し直す前に出しているので、二重にしない）。
//
// git は呼ばない（設計書 24 章）。記録に失敗しても止めない（次も出るだけ）。
func warnManualGit(d Deps, client docker.Client, p project.Project, home string, dd dirs, ci docker.Info) {
	if _, inner := d.LookupEnv(secret.InnerEnv); inner {
		return
	}
	found := gitwarn.Inspect(gitwarn.Env{
		Root:          p.Root,
		Home:          home,
		XDGConfigHome: lookup(d, "XDG_CONFIG_HOME", ""),
	})

	var shown []gitwarn.Finding
	record := filepath.Join(dd.state, "gitwarn", p.Key)
	if len(found) == 0 {
		// のちにまた見つかったら出すよう、記録を消す
		if err := os.Remove(record); err != nil && !errors.Is(err, fs.ErrNotExist) {
			info(d, "注意: 前回の git の注意の記録を消せませんでした")
		}
	} else {
		fp := gitwarn.Fingerprint(gitwarn.Lines(p.Root, found))
		if ci.State == docker.Missing || readRecord(record) != fp {
			shown = found
			writeRecord(record, fp)
		}
	}
	if ci.State != docker.Missing {
		if f, ok := writableGit(client, p, ci); ok {
			shown = append(shown, f)
		}
	}
	for _, l := range gitwarn.Lines(p.Root, shown) {
		info(d, "%s", l)
	}
}

// writableGit は、既存のコンテナで、プロジェクトの .git がコンテナから書けるかを調べる。
// .git を読み取り専用でマウントするのは、作成時に .git があったときだけ（8 章）。
// .git なしで作ったコンテナでは、あとからできた .git（コンテナが作っても、ホストで git init しても）は
// コンテナが書けるので、core.fsmonitor などでホストの git status だけでコードが動く。
func writableGit(client docker.Client, p project.Project, ci docker.Info) (gitwarn.Finding, bool) {
	// リンクの .git は使わず、マウントもしない（24 章）。ないなら手動の git 操作もない
	if !project.PlainGit(p.Root) {
		return gitwarn.Finding{}, false
	}
	dotGit := filepath.Join(p.Root, ".git")
	switch ci.Git {
	case "1":
		return gitwarn.Finding{}, false
	case "0":
		return gitwarn.Finding{Kind: gitwarn.WritableGit, Path: dotGit}, true
	}
	// sigil.git ラベルより前に作ったコンテナ。マウントを読んで確かめる
	ro, err := client.HasReadOnlyMount(p.ContainerName, p.ContainerPath+"/.git")
	if err != nil {
		return gitwarn.Finding{Kind: gitwarn.Unknown, Path: dotGit, Note: "コンテナの .git のマウントを確かめられません"}, true
	}
	if !ro {
		return gitwarn.Finding{Kind: gitwarn.WritableGit, Path: dotGit}, true
	}
	return gitwarn.Finding{}, false
}

// readRecord は、前回の注意のハッシュを読む。なければ空。
func readRecord(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// writeRecord は、注意のハッシュを記録する。承認記録と同じく、フォルダは本人だけが読める形にする。
func writeRecord(p, fp string) {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(p, []byte(fp+"\n"), 0o600)
}
