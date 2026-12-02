// Package gitpath は、git の設定に書かれたパスを解決し、それが作業ツリーの中（.git の外）を
// 指すかを判定する。sigil commit（拒否する条件）と、手動の git 操作の注意（設計書 25 章）が
// 同じ規則を使うように、1 か所にまとめる。
//
// 作業ツリーの中はコンテナが自由に書き換えられる。.git はコンテナから読み取り専用なので、
// .git の中は安全とみなす（設計書 8 章・17 章）。
package gitpath

import (
	"path/filepath"
	"strings"
)

// InWorktree は p が root の中で、かつ dotGit の外かを返す。
// 見かけのパスと、リンクを解いた実体のパスの、どちらかが中なら中とみなす
// （作業ツリーの外に見えて、リンクをたどると中に入るパスを見逃さないため）。
func InWorktree(root, dotGit, p string) bool {
	return lexInWorktree(root, dotGit, filepath.Clean(p)) ||
		lexInWorktree(Resolve(root), Resolve(dotGit), Resolve(p))
}

// lexInWorktree は、見かけのパスだけで InWorktree を判定する。
func lexInWorktree(root, dotGit, p string) bool {
	return Within(root, p) && !Within(dotGit, p)
}

// Within は p が dir そのものか、その下にあるかを、見かけのパスだけで返す。
func Within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// AbsFrom は、p が相対パスなら base から解決し、整えて返す。
func AbsFrom(base, p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p)
}

// Resolve はリンクを解いた実体のパスを返す（macOS の /var → /private/var など）。
// 存在しないパスは、存在する一番深い親を解いて、残りをつなぐ。
func Resolve(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for q := p; ; {
		if e, err := filepath.EvalSymlinks(q); err == nil {
			return filepath.Join(e, rest)
		}
		parent := filepath.Dir(q)
		if parent == q {
			return p
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = parent
	}
}

// expandHome は、先頭の ~/ をホームに置き換える。home が空なら置き換えない。
// ~user/ は git と違って展開しない（呼ぶ側では相対パスとして扱われ、作業ツリーの中とみなされる。
// 注意を出す側に倒れる）。
func expandHome(home, v string) string {
	if home != "" && strings.HasPrefix(v, "~/") {
		return filepath.Join(home, v[2:])
	}
	return v
}

// IncludePath は、include.path / includeIf.*.path の値 v を解決する。
// 先頭の ~/ はホーム、相対パスは、値が書かれた設定ファイル origin のあるフォルダから（git と同じ）。
func IncludePath(home, origin, v string) string {
	return AbsFrom(filepath.Dir(origin), expandHome(home, v))
}

// HooksDir は、core.hooksPath の値 v から、フックの場所を求める。
// 先頭の ~/ はホーム、相対パスと空の値は作業ツリーの最上位 root から
// （git は最上位でフックを実行するため）。%(prefix)/ には対応しない。
func HooksDir(home, root, v string) string {
	return AbsFrom(root, expandHome(home, v))
}
