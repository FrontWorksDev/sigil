// Package gitwarn は、利用者がホストで手動の git 操作（git add / commit / status / push など）をしたときに、
// コンテナが書き換えたものがホストで実行・読み込みされる構成を見つける（設計書 25 章、issue #20）。
//
// git は呼ばない（設計書 24 章: 信頼できないリポジトリの中で、ホストの外部コマンドを動かさない）。
// 代わりに、コンテナから読み取り専用の .git の中（設定と index）と、作業ツリーの外にある利用者の
// 全体の設定を、自分で読む。作業ツリーの中のファイルは開かない（中身はコンテナが決められるため）。
// 分からないときは、注意を出す側に倒す。
package gitwarn

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/gitpath"
)

// Kind は、見つけたものの種類。
type Kind int

const (
	// HooksPath は、core.hooksPath が作業ツリーの中を指している。
	HooksPath Kind = iota
	// Include は、作業ツリーの中のファイルが git の設定として読み込まれる（include / includeIf）。
	Include
	// Hook は、.git/hooks に、ホストの git が実行するフックがある。
	Hook
	// Submodule は、index にサブモジュール（gitlink）がある。
	Submodule
	// HooksLink は、.git/hooks そのものが、作業ツリーの中へのリンクになっている。Path はリンクを解いた先。
	HooksLink
	// GitDir は、git のフォルダ（gitfile の gitdir: や commondir の先）が作業ツリーの中にある。
	GitDir
	// WritableGit は、.git なしで作ったコンテナのあとにできた .git で、コンテナから書ける（app が足す）。
	WritableGit
	// Unknown は、確かめられなかった（読めない、形が分からない）。Note に理由。
	Unknown
)

// Finding は、見つけたもの 1 つ。Path は生のパス（表示する側で無害化する）。
type Finding struct {
	Kind Kind
	Path string
	// Note は Unknown の理由。sigil が決めた文だけを入れる（ファイルの中身や OS のエラーの文を入れない）。
	Note string
}

// Env は、Inspect に渡すもの。パスはリンクを解いた絶対パス。
type Env struct {
	Root string // プロジェクトの最上位（project.Project.Root）
	Home string // ホーム。空なら ~/ を展開しない
	// XDGConfigHome は $XDG_CONFIG_HOME の値。空なら git と同じく ~/.config を使う。
	XDGConfigHome string
}

// maxIncludeDepth は、include をたどる深さの上限（git の MAX_INCLUDE_DEPTH と同じ）。
const maxIncludeDepth = 10

// maxConfigReads は、1 回の Inspect で読む設定ファイルの数の上限。git と同じく、連なりの外では
// 同じファイルをもう一度読むので、同じファイルを何度も include する形では、読む回数が深さに対して
// 指数的に増える。全体の量に上限を付ける（コミット後のセキュリティレビューの指摘）。
const maxConfigReads = 100

// maxSmallFile は、gitfile と commondir のファイルとして読む大きさの上限。
const maxSmallFile = 64 << 10

// hookNames は、githooks(5) にある名前。ほかの名前のファイルは git が実行しないので数えない。
var hookNames = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push",
	"pre-receive", "update", "proc-receive", "post-receive", "post-update",
	"reference-transaction", "push-to-checkout", "pre-auto-gc", "post-rewrite",
	"sendemail-validate", "fsmonitor-watchman", "post-index-change",
	"p4-changelist", "p4-prepare-changelist", "p4-post-changelist", "p4-pre-submit",
}

// Inspect は、手動の git 操作が危険になる構成を探す。.git がない・シンボリックリンクなら何も返さない
// （リンクの .git は project.Resolve が使わず、注意も出している）。
func Inspect(e Env) []Finding {
	in := &inspector{env: e, dotGit: filepath.Join(e.Root, ".git"), visited: map[string]bool{}}
	in.run()
	return in.out
}

type inspector struct {
	env       Env
	dotGit    string // <Root>/.git（フォルダか gitfile）
	gitDir    string
	commonDir string
	out       []Finding
	// visited は、今たどっている include の連なりにあるファイル（循環を止めるため）。
	// 読み終えたら外す。git は同じファイルが 2 回 include されたら 2 回読み、後の値が前を上書きするので、
	// 連なりの外で一度読んだファイルも、もう一度読む（読み飛ばすと core.hooksPath の判定がずれる）
	visited map[string]bool
	// reads は読んだ設定ファイルの数、overRead は上限を超えたことを知らせたか
	reads    int
	overRead bool
	// hooksPath は、展開した順で最後の core.hooksPath の値（hasHooksPath が偽なら未設定）
	hooksPath    string
	hasHooksPath bool
	sha256       bool
}

func (in *inspector) add(k Kind, p string) { in.out = append(in.out, Finding{Kind: k, Path: p}) }

func (in *inspector) unknown(p, note string) {
	// 同じファイルを何度も読む形では、同じ注意が繰り返し出るので、1 つにまとめる
	f := Finding{Kind: Unknown, Path: p, Note: note}
	for _, o := range in.out {
		if o == f {
			return
		}
	}
	in.out = append(in.out, f)
}

// inWorktree は、p が作業ツリーの中（.git の外）か。見かけとリンクを解いたパスの両方で見る。
func (in *inspector) inWorktree(p string) bool {
	return gitpath.InWorktree(in.env.Root, in.dotGit, p)
}

func (in *inspector) run() {
	if !in.findGitDir() {
		return
	}
	in.readConfigs()
	in.checkHooks()
	in.checkIndex()
}

// findGitDir は、git のフォルダと共通のフォルダを決める。続けて調べられないときは偽。
func (in *inspector) findGitDir() bool {
	fi, err := os.Lstat(in.dotGit)
	if err != nil {
		return false
	}
	switch {
	case fi.IsDir():
		in.gitDir, in.commonDir = in.dotGit, in.dotGit
		return true
	case !fi.Mode().IsRegular():
		return false
	}
	// gitfile。.git は読み取り専用でマウントされるので中身は信頼できるが、指す先は確かめる
	v, ok := in.firstLine(in.dotGit)
	if !ok {
		return false
	}
	rest, found := strings.CutPrefix(v, "gitdir: ")
	if !found || rest == "" {
		in.unknown(in.dotGit, "git のフォルダの場所（gitdir:）を読めません")
		return false
	}
	in.gitDir = gitpath.AbsFrom(in.env.Root, rest)
	if in.inWorktree(in.gitDir) {
		// 設定もフックもコンテナが書けるので、ほかの注意は意味がない
		in.add(GitDir, in.gitDir)
		return false
	}
	in.commonDir = in.gitDir
	cf := filepath.Join(in.gitDir, "commondir")
	if _, err := os.Lstat(cf); err == nil {
		v, ok := in.firstLine(cf)
		if !ok {
			return false
		}
		in.commonDir = gitpath.AbsFrom(in.gitDir, v)
		if in.inWorktree(in.commonDir) {
			in.add(GitDir, in.commonDir)
			return false
		}
	}
	return true
}

// firstLine は、git と同じく最初の行だけを読み、末尾の改行と空白を除く。読めなければ注意を足して偽。
func (in *inspector) firstLine(p string) (string, bool) {
	b, _, err := readRegular(p, false, maxSmallFile)
	if err != nil {
		in.unknown(p, "読めません")
		return "", false
	}
	line, _, _ := bytes.Cut(b, []byte("\n"))
	return strings.TrimRight(string(line), " \t\r"), true
}

// readConfigs は、git と同じ順に設定ファイルを読む（全体の XDG → ~/.gitconfig → リポジトリ → worktree）。
// システムの設定と、GIT_CONFIG_GLOBAL などの環境変数で指定した設定は読まない（25 章「受け入れるリスク」）。
func (in *inspector) readConfigs() {
	if h := in.env.Home; h != "" {
		xdg := in.env.XDGConfigHome
		if xdg == "" {
			xdg = filepath.Join(h, ".config")
		}
		// 全体の設定は dotfiles の管理でリンクにすることが多いので、リンクをたどる
		in.readConfig(filepath.Join(xdg, "git", "config"), true, 0, false)
		in.readConfig(filepath.Join(h, ".gitconfig"), true, 0, false)
	}
	in.readConfig(filepath.Join(in.commonDir, "config"), false, 0, true)
	// git は extensions.worktreeConfig が真のときだけ読むが、常に読む（注意を出す側に倒す）
	in.readConfig(filepath.Join(in.gitDir, "config.worktree"), false, 0, false)
}

// readConfig は設定ファイル p を読み、include をその場でたどる。repo はリポジトリの設定か
// （extensions.objectFormat はリポジトリの設定でだけ意味がある）。
func (in *inspector) readConfig(p string, follow bool, depth int, repo bool) {
	key := gitpath.Resolve(p)
	if in.visited[key] {
		return
	}
	if in.reads >= maxConfigReads {
		if !in.overRead {
			in.overRead = true
			in.unknown(p, "include が多すぎます")
		}
		return
	}
	in.reads++
	in.visited[key] = true
	defer delete(in.visited, key)
	b, exists, err := readRegular(p, follow, maxConfigSize)
	if !exists {
		return
	}
	if err != nil {
		in.unknown(p, readNote(err))
		return
	}
	entries, err := parseConfig(b)
	if err != nil {
		in.unknown(p, "git の設定として読めません")
		return
	}
	for _, e := range entries {
		switch {
		case e.Name == "core.hookspath" && e.HasValue:
			in.hooksPath, in.hasHooksPath = e.Value, true
		case repo && e.Name == "extensions.objectformat":
			in.sha256 = strings.EqualFold(e.Value, "sha256")
		case isIncludePath(e.Name) && e.HasValue:
			inc := gitpath.IncludePath(in.env.Home, p, e.Value)
			if in.inWorktree(inc) {
				// 作業ツリーの中のファイルは開かない。まだなくても、のちに作られると読み込まれる
				in.add(Include, inc)
				continue
			}
			if depth+1 > maxIncludeDepth {
				in.unknown(inc, "include が深すぎます")
				continue
			}
			// includeIf の条件は評価せず、常に当てはまるものとして読む（見逃さない側に倒す）
			in.readConfig(inc, true, depth+1, false)
		}
	}
}

// isIncludePath は、include.path か includeIf.<条件>.path か。
func isIncludePath(name string) bool {
	return name == "include.path" || (strings.HasPrefix(name, "includeif.") && strings.HasSuffix(name, ".path"))
}

// readNote は、読めなかった理由を、sigil が決めた文にする（OS のエラーの文にはパスが入るので使わない）。
func readNote(err error) string {
	switch {
	case errors.Is(err, errNotRegular):
		return "普通のファイルではありません"
	case errors.Is(err, fs.ErrPermission):
		return "読む権限がありません"
	default:
		return "読めません"
	}
}

// checkHooks は、core.hooksPath と .git/hooks を調べる。
func (in *inspector) checkHooks() {
	def := filepath.Join(in.commonDir, "hooks")
	dir := def
	if in.hasHooksPath {
		dir = gitpath.HooksDir(in.env.Home, in.env.Root, in.hooksPath)
		if in.inWorktree(dir) {
			in.add(HooksPath, dir)
			return
		}
		// 作業ツリーの外（利用者の全体のフックなど）は、利用者が入れたものなので調べない
		if gitpath.Resolve(dir) != gitpath.Resolve(def) {
			return
		}
	}
	// .git/hooks そのものが作業ツリーの中へのリンクなら、中のフックはコンテナが書ける。
	// 今はフックがなくても、のちにコンテナが置けばホストの git が実行するので、フックの有無によらず知らせる
	// （.git は読み取り専用でも、リンクの先は作業ツリーの中）
	if in.inWorktree(def) {
		in.add(HooksLink, gitpath.Resolve(def))
		return
	}
	for _, name := range hookNames {
		p := filepath.Join(dir, name)
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			in.unknown(p, readNote(err))
			continue
		}
		// リンクは、作業ツリーの中のスクリプトを指す形が多い（ln -s ../../scripts/pre-commit）
		if fi.Mode()&fs.ModeSymlink != 0 || (fi.Mode().IsRegular() && fi.Mode()&0o111 != 0) {
			in.add(Hook, p)
		}
	}
}

// checkIndex は、index にサブモジュール（gitlink）があるかを調べる。
func (in *inspector) checkIndex() {
	p := filepath.Join(in.gitDir, "index")
	f, err := openRegular(p, false)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		in.unknown(p, readNote(err))
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		in.unknown(p, "読めません")
		return
	}
	oidLen := 20
	if in.sha256 {
		oidLen = 32
	}
	sub, err := findGitlink(f, fi.Size(), oidLen)
	var ce corruptError
	switch {
	case errors.Is(err, errSplitIndex):
		in.unknown(p, "split index なので、サブモジュールの有無を確かめられません")
	case errors.As(err, &ce):
		in.unknown(p, "サブモジュールの有無を確かめられません（"+string(ce)+"）")
	case err != nil:
		in.unknown(p, "読めません")
	case sub != "":
		in.add(Submodule, filepath.Join(in.env.Root, filepath.FromSlash(sub)))
	}
}
