package gitwarn

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/gitpath"
	"github.com/FrontWorksDev/sigil/internal/ui"
)

// maxShown は、パスや値を表示する最大の文字数。コンテナが決められる長いパスで画面を埋められないように。
const maxShown = 200

// Lines は、注意の文を組み立てる。注意の文はここでだけ組み立てる（設計書 25 章「注意の出し方」）。
// 返す各行には "sigil: " を付けない（出す側が付ける）。見つけたものがなければ nil。
//
// パスはコンテナが決められる名前を含むので、すべて show を通す。改行で偽の "sigil:" の行を
// 作られたり、端末を操作する文字を送られたりしないように。
func Lines(root string, fs []Finding) []string {
	if len(fs) == 0 {
		return nil
	}
	out := []string{"注意: ホストで手動の git 操作をすると、コンテナが書き換えたものがホストで動くおそれがあります"}
	commitOK := true
	shownSubmodule := false
	for _, f := range fs {
		p := show(root, f.Path)
		var s string
		switch f.Kind {
		case HooksPath:
			s = "core.hooksPath が作業ツリーの中（" + p + "）を指しています"
		case Include:
			s = "作業ツリーの中のファイル（" + p + "）が git の設定として読み込まれます"
			commitOK = false
		case HooksLink:
			s = ".git/hooks が作業ツリーの中（" + p + "）へのリンクです。そこに置かれたフックがホストの git で実行されます"
		case Hook:
			s = p + " がホストの git で実行されます（作業ツリーのファイルを使うことが多い）"
		case Submodule:
			// 多いと長くなるので、最初の 1 つだけ
			if shownSubmodule {
				continue
			}
			shownSubmodule = true
			s = "サブモジュール（" + p + "）があります。ホストの git status / git add が、その中の（コンテナが書き換えられる）設定を読みます"
			commitOK = false
		case GitDir:
			s = "git のフォルダが作業ツリーの中（" + p + "）にあります"
			commitOK = false
		case WritableGit:
			s = ".git はこのコンテナの作成後にでき、コンテナから書き換えられます。中身（config・hooks）を確かめてから、sigil stop で作り直してください"
			commitOK = false
		case Unknown:
			// 確かめられなかっただけで、sigil commit が使えないとは限らない。案内は変えない
			// （「sigil commit も対応していません」と出すと、手動のコミットに流れかねないため）
			s = p + " を確かめられませんでした（" + clip(ui.EscapeLine(f.Note)) + "）"
		default:
			continue
		}
		out = append(out, "  - "+s)
	}
	if commitOK {
		out = append(out, "  コミットは sigil commit で行ってください（フックはコンテナで実行されます）")
	} else {
		out = append(out, "  ホストで git を使う前に、上の場所の中身を確かめてください（sigil commit も対応していません）")
	}
	return out
}

// Fingerprint は、注意の文のハッシュ。前回と同じ注意かどうかを比べるために記録する。
// 文だけから作る（.git の更新時刻などを混ぜると、コンテナが記録を左右できる余地が増えるため）。
func Fingerprint(lines []string) string {
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// show は、パスを表示の形にする。Root の中なら Root からの相対パス、外なら絶対パス。
func show(root, p string) string {
	if p == "" {
		return ""
	}
	if gitpath.Within(root, p) {
		if rel, err := filepath.Rel(root, p); err == nil {
			p = rel
		}
	}
	return clip(ui.EscapeLine(p))
}

// clip は、maxShown 文字を超えたら切って … を付ける。
func clip(s string) string {
	r := []rune(s)
	if len(r) <= maxShown {
		return s
	}
	return string(r[:maxShown]) + "…"
}
