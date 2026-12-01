// Package project は、カレントディレクトリからプロジェクトを特定し、
// コンテナ名やコンテナ内のパスを決める。
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Project は 1 つのプロジェクトと、それに対応するコンテナの情報。
type Project struct {
	Root          string // ホスト側の最上位フォルダ（シンボリックリンク解決済み）
	Name          string // フォルダ名
	Key           string // Root の SHA-256 の先頭 8 文字。承認記録のファイル名にも使う
	ContainerName string // sigil-<safe>-<key>
	ContainerPath string // /workspace/<フォルダ名>

	// IgnoredGit は、Resolve が見つけたのに使わなかった .git の場所（なければ空）。IgnoredGitReason はその理由。
	// cwd をプロジェクトにした理由を、利用者に知らせるため。
	IgnoredGit       string
	IgnoredGitReason string
}

// New は解決済みの絶対パス root から Project を作る。
// key はプロジェクトのフルパスから決まるので、同じフォルダなら、いつも同じコンテナ名・承認記録になる。
func New(root string) Project {
	name := filepath.Base(root)
	sum := sha256.Sum256([]byte(root))
	key := hex.EncodeToString(sum[:])[:8]

	// WakaTime などはフォルダ名からプロジェクト名を判定するので、なるべくそのまま使う。
	// ただし ":" と "," は docker の -v の区切りと衝突するので、その場合だけ安全な名前にする。
	inner := name
	if strings.ContainsAny(name, ":,") {
		inner = SafeName(name)
	}
	return Project{
		Root:          root,
		Name:          name,
		Key:           key,
		ContainerName: "sigil-" + SafeName(name) + "-" + key,
		ContainerPath: "/workspace/" + inner,
	}
}

// SafeName は [A-Za-z0-9_.-] 以外の各バイトを "-" に置き換え、先頭 40 バイトに切り詰める。
// 文字ではなくバイト単位で処理する（もとのシェル版の tr -c / cut -c と同じ結果にしたため）。
func SafeName(name string) string {
	b := []byte(name)
	for i, c := range b {
		ok := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
			c == '_' || c == '.' || c == '-'
		if !ok {
			b[i] = '-'
		}
	}
	if len(b) > 40 {
		b = b[:40]
	}
	return string(b)
}

// ホームの中で、秘密情報や、ホストで実行される設定を含む場所。
// その中や、それを含むフォルダは、コンテナにマウントしない。
//   - ~/.config には 1Password CLI の設定、gh のトークン、sigil の全体設定（承認なしで使われる）がある
//   - ~/Library には Keychain やアプリの認証情報がある
var sensitiveInHome = []string{".ssh", ".aws", ".gnupg", ".docker", ".config", "Library"}

// samePath は a と b が同じ場所かを返す。
// macOS の APFS は大文字小文字を区別しないので、文字列ではなくファイルの同一性で比べる。
// どちらかが存在しなければ、大文字小文字を無視した文字列で比べる。
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if fa, err := os.Stat(a); err == nil {
		if fb, err := os.Stat(b); err == nil {
			return os.SameFile(fa, fb)
		}
	}
	return strings.EqualFold(a, b)
}

// within は p が base そのものか、その中にあるかを返す。
func within(p, base string) bool {
	p = filepath.Clean(p)
	for {
		if samePath(p, base) {
			return true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return false
		}
		p = parent
	}
}

// errTooBroad は、CheckSafe で、ホームや / そのものを指したことを表す。
// 直し方は呼ぶ側で違う（プロジェクトなら実行する場所、ro_root なら全体設定）ので、案内は呼ぶ側で足す。
var errTooBroad = errors.New("全体はマウントできません")

// CheckSafe は、マウントすると危険な場所を拒否する。
// ホームやその上をマウントすると、~/.ssh や ~/.aws がコンテナから見えてしまう。
// extra は、ほかに守る場所（sigil の状態フォルダなど）。
func CheckSafe(root, home string, extra ...string) error {
	for _, p := range []string{"/", "/Users", "/home", home} {
		if samePath(root, p) {
			return fmt.Errorf("%s %w", root, errTooBroad)
		}
	}
	if within(home, root) {
		return fmt.Errorf("%s はホームディレクトリを含むのでマウントできません", root)
	}
	sensitive := append([]string(nil), extra...)
	for _, s := range sensitiveInHome {
		sensitive = append(sensitive, filepath.Join(home, s))
	}
	// 守る場所がシンボリックリンクなら、実体の場所も守る。dotfiles を ~/src/dotfiles に置き、
	// ~/.config -> ~/src/dotfiles/config とリンクしていると、within(s, root) は s の文字列の親
	// （~/.config → ~ → ...）しかたどらないので、~/src/dotfiles をマウントさせてしまう
	// 数珠つなぎのリンク（~/.config -> ~/src/dotfiles/config -> ~/store/config）では、途中のリンクの場所も守る。
	// 途中のリンクを張り替えられると、守る場所そのものを別の場所に向けられるため（/code-review）
	for _, s := range append([]string(nil), sensitive...) {
		for _, lp := range linkChain(s, s) {
			if lp.path != s {
				sensitive = append(sensitive, lp.path)
			}
		}
	}
	for _, s := range sensitive {
		if within(root, s) {
			return fmt.Errorf("%s は秘密情報を含む場所（%s）の中なので、マウントできません", root, s)
		}
		if within(s, root) {
			return fmt.Errorf("%s は秘密情報を含む場所（%s）を含むので、マウントできません", root, s)
		}
	}
	// ホームの下の守る場所の中にあるリンクの実体も守る（設計書 23 章）。~/.config は実体のフォルダで、
	// ~/.config/nvim -> ~/src/dotfiles/nvim のように中身だけを dotfiles に置いていると、~/src/dotfiles は
	// ~/.config の外なので開けてしまう。そのコードが Neovim の設定の Lua を書き換えると、全コンテナと
	// ホストの Neovim で実行される（~/.config/gh などのトークン、~/.config/sigil/config も同じ）。
	// エラーには原因のリンクを添える。~/.config/x -> ~/src のような広いリンクでは ~/src の中のすべての
	// プロジェクトが拒否されるので、直す場所を分かるようにする。
	for _, lp := range sensitiveLinks(home) {
		where := lp.path + "、" + lp.link + " のリンクの先"
		if within(root, lp.path) {
			return fmt.Errorf("%s は秘密情報を含む場所（%s）の中なので、マウントできません", root, where)
		}
		if within(lp.path, root) {
			return fmt.Errorf("%s は秘密情報を含む場所（%s）を含むので、マウントできません", root, where)
		}
	}
	return nil
}

// linkedPlace は、守る場所の中のリンク（link）のせいで守る場所になったパス（path）。
type linkedPlace struct {
	path, link string
}

const (
	// configLinkDepth は、~/.config の中のリンクを探す深さ。stow でファイルごとにリンクした
	// ~/.config/nvim/lua/plugins/x.lua（深さ 4）が収まるようにする
	configLinkDepth = 4
)

// sensitiveLinkBudget は、~/.config の直下のフォルダごとに、深く探すときに見る項目の数の上限。入るたびに走るので、大きなフォルダで遅くしない。
// 直下の項目はこの上限に数えず、必ず見る（上限を超えた先の深いリンクだけを見ない）。テストで小さくするため変数にする
var sensitiveLinkBudget = 5000

// sensitiveLinks は、ホームの下の守る場所（sensitiveInHome）の中にあるリンクと、その実体・途中のリンクの場所を返す。
// 直下の項目は上限なしに必ず見る。そのあと ~/.config だけを configLinkDepth まで、上限
// （sensitiveLinkBudget）の中で深く見る（~/Library は大きく、深く見ると遅いため直下だけ）。
// 上限を直下にも数えると、前のほうの大きなフォルダ（gcloud のログなど）で使い切り、後ろの ~/.config/nvim の
// リンクを見落とす（セキュリティレビュー）。探すときにリンクはたどらない。読めないもの（権限がない、壊れたリンク）は
// 飛ばす。判定を足すための確かめで、関係のない壊れたリンクで sigil を使えなくしないため。
func sensitiveLinks(home string) []linkedPlace {
	var out []linkedPlace
	type deep struct{ dir, shown string }
	var later []deep
	for _, name := range sensitiveInHome {
		dir := filepath.Join(home, name)
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			dir = r
		}
		// 途中で読めなくなっても、読めた分は確かめる（読めた分を捨てると、そこにある dotfiles のリンクを見落とす）
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			p, s := filepath.Join(dir, e.Name()), filepath.Join(home, name, e.Name())
			switch {
			case e.Type()&fs.ModeSymlink != 0:
				out = append(out, linkChain(p, s)...)
			case e.IsDir() && name == ".config":
				later = append(later, deep{p, s})
			}
		}
	}
	// 上限は ~/.config の直下のフォルダごとに数える。全体で共有すると、前のほうの大きなフォルダで使い切り、
	// ほかのフォルダの中のリンクを見落とす（セキュリティレビュー）。1 つのフォルダの中で上限を超えた先は見ない
	// （設計書 23 章「受け入れるリスク」）
	for _, d := range later {
		budget := sensitiveLinkBudget
		collectLinks(d.dir, d.shown, configLinkDepth-2, &budget, &out)
	}
	return out
}

// collectLinks は dir の中のリンクを、上限 budget の中で集める。shown はエラーに出す、ホームから書いた形のパス。
// depth が残っていれば、実体のフォルダ（リンクではないもの）にだけ降りる。
func collectLinks(dir, shown string, depth int, budget *int, out *[]linkedPlace) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if *budget <= 0 {
			return
		}
		*budget--
		p, s := filepath.Join(dir, e.Name()), filepath.Join(shown, e.Name())
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			*out = append(*out, linkChain(p, s)...)
		case e.IsDir() && depth > 0:
			collectLinks(p, s, depth-1, budget, out)
		}
	}
}

// linkChain は、p をパスの要素ごとに 1 つずつ解決し、途中で出会ったリンクの場所をすべてと、最後の実体を返す
// （link は shown）。最後の実体だけを守ると、途中のリンク（~/src/dotfiles/nvim -> ~/store/nvim や、パスの途中の
// フォルダのリンク ~/src/dotfiles/linkdir -> ~/store）が開けるフォルダにあれば、そこのコードに張り替えられてしまう
// （/code-review、セキュリティレビュー）。リンクの場所は、解決済みの親の下の形にし、root（解決済み）と比べられるようにする。
// 先がなくなっても、それまでに出会ったリンクの場所は返す（守る場所が増えるだけなので安全側）。
func linkChain(p, shown string) []linkedPlace {
	var out []linkedPlace
	rest := splitPath(filepath.Clean(p))
	cur := "/"
	for hops := 0; len(rest) > 0; {
		c := rest[0]
		rest = rest[1:]
		switch c {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, c)
		fi, err := os.Lstat(next)
		if err != nil {
			// 先がない（または読めない）ときも、そこから先のパスを守る。~/.config/nvim -> ~/src/dotfiles/nvim で
			// nvim がまだないとき、~/src/dotfiles を開いたコードに nvim を作られ、ホストの Neovim に読ませられるため
			// （セキュリティレビュー）。守る場所が増えるだけなので安全側
			return append(out, linkedPlace{filepath.Join(append([]string{next}, rest...)...), shown})
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			cur = next
			continue
		}
		if hops++; hops > 40 { // 循環するリンクで止まらなくならないように
			return out
		}
		out = append(out, linkedPlace{next, shown})
		t, err := os.Readlink(next)
		if err != nil {
			return out
		}
		if filepath.IsAbs(t) {
			cur = "/"
		}
		rest = append(splitPath(t), rest...)
	}
	return append(out, linkedPlace{cur, shown})
}

// checkNoNestedRepos は、git リポジトリではないフォルダの直下に、別の git リポジトリがないかを確かめる。
// あると、その .git（ホストの git が実行する hooks を含む）が書き込める状態でマウントされてしまう。
func checkNoNestedRepos(root string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(root, e.Name(), ".git")); err == nil {
			return fmt.Errorf("%s は git リポジトリではなく、中に別のリポジトリ（%s）があります。リポジトリのフォルダで実行してください", root, e.Name())
		}
	}
	return nil
}

// Resolve は cwd からプロジェクトを特定する。cwd から上へ .git を探し、最初に見つかった場所を
// プロジェクトにする。見つからなければ cwd をプロジェクトにする。
// extra は CheckSafe に渡す、ほかに守る場所。
//
// git rev-parse --show-toplevel は使わない（issue #24 の設計段階のセキュリティレビュー）。
// git の答えは .git/config の core.worktree や、.git ファイルの gitdir: で変えられ、
// どちらもコンテナのコードが書ける。以前はその答えをそのままプロジェクトにしていたので、
// core.worktree にほかのプロジェクトを含むフォルダを書くと、次の sigil でそこを書き込み可能で
// マウントさせられた。.git の場所だけで決めれば、プロジェクトは必ず cwd かその上になり、
// 信頼できないリポジトリの中で外部コマンドを動かすこともない。
func Resolve(cwd, home string, extra []string) (Project, error) {
	cwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return Project{}, err
	}
	// ホームがシンボリックリンク経由でも比べられるように解決する（存在しなければそのまま）
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}

	root, isRepo, ignored, reason := findRepoTop(cwd)
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Project{}, err
	}
	if err := CheckSafe(root, home, extra...); err != nil {
		if errors.Is(err, errTooBroad) {
			// ホームなどで実行したとき。プロジェクトのフォルダに移れば済むので、そう案内する
			return Project{}, fmt.Errorf("%w。プロジェクトのフォルダで実行してください", err)
		}
		return Project{}, err
	}
	// docker の -v は ":" で区切るので、ホスト側のパスに ":" があると、別のパスをマウントしたり失敗したりする
	if strings.Contains(root, ":") {
		return Project{}, fmt.Errorf(`%s には ":" が含まれているので、docker にマウントできません。フォルダ名を変えてください`, root)
	}
	if !isRepo {
		if err := checkNoNestedRepos(root); err != nil {
			return Project{}, err
		}
	}
	p := New(root)
	p.IgnoredGit, p.IgnoredGitReason = ignored, reason
	return p, nil
}

// findRepoTop は、dir から上へ .git（フォルダでもファイルでもよい）を探し、それがある場所を返す。
// 見つからなければ dir と false を返す。.git の中で実行したとき（dir が .git の中）は、
// その .git を持つリポジトリの最上位を返す。最初に見つけた .git を使わなかったときは、その場所と理由も返す
// （利用者に知らせるため）。
//
// .git の中身（config、gitdir:）は読まない。返す場所は必ず dir かその上なので、
// コンテナのコードが .git を書き換えても、cwd と関係のない場所をプロジェクトにはできない。
// プロジェクトの最上位の .git は読み取り専用でマウントしている（8 章）ので、コンテナから消して
// 上の階層をプロジェクトにすることもできない。
//
// 最初に見つけた .git が次のどれかなら、それより上は見ずに dir を返す（git の safe.directory と同じ考え。checkRepo）。
//   - シンボリックリンク。docker は -v のホスト側のリンクをたどるので、<root>/.git を読み取り専用でマウントすると、
//     リンク先（~/.ssh など）がコンテナから読める。リンクはコンテナのコードがサブフォルダに作れる
//     （/code-review の指摘。実機で確かめた）。git がリンクの .git を作ることはない
//   - フォルダでも普通のファイルでもない
//   - 自分のものでない。/Users/Shared や /private/tmp のような誰でも書けるフォルダに、ほかのユーザーが .git を
//     置くと、その下で実行したときにフォルダ全体を書き込み可能でマウントさせられるため（/code-review の指摘）
//   - ハードリンクが複数ある普通のファイル。macOS ではほかのユーザーのファイルにもハードリンクを作れるので、
//     持ち主の確かめだけでは、自分のファイルへのハードリンクを置かれたときに通ってしまう
//   - .git を置いたフォルダ（最上位にする場所）が自分のものでない。フォルダはハードリンクできず、ほかのユーザーが
//     自分の持ち物のフォルダを作ることもできないので、ハードリンクの手口はここで確実に止まる
//     （コミット後の独立したセキュリティレビューの指摘）
func findRepoTop(dir string) (root string, isRepo bool, ignored, reason string) {
	for p := dir; ; {
		if filepath.Base(p) == ".git" {
			// .git の中では、その親がリポジトリの最上位
			if st, why := checkRepo(filepath.Dir(p), p); st != gitMine {
				return dir, false, p, why
			}
			return filepath.Dir(p), true, "", ""
		}
		git := filepath.Join(p, ".git")
		switch st, why := checkRepo(p, git); st {
		case gitMine:
			return p, true, "", ""
		case gitForeign:
			return dir, false, git, why
		}
		parent := filepath.Dir(p)
		if parent == p {
			return dir, false, "", ""
		}
		p = parent
	}
}

type gitState int

const (
	gitNone    gitState = iota // ない（上の階層を探し続ける）
	gitMine                    // 自分の、本物のフォルダかファイル
	gitForeign                 // 使わない（理由は checkGit / checkRepo が返す）
)

// checkRepo は、root をリポジトリの最上位にしてよいかを、git（root の .git）と root 自身で判定する。
// .git がなければ gitNone（root の持ち主は問わず、上の階層を探し続ける）。
func checkRepo(root, git string) (gitState, string) {
	st, why := checkGit(git)
	if st != gitMine {
		return st, why
	}
	fi, err := os.Lstat(root)
	if err != nil || !ownedByMe(fi) {
		return gitForeign, "置いたフォルダが、ほかのユーザーのもの"
	}
	return gitMine, ""
}

// checkGit は path（.git）を、リンクをたどらずに（os.Lstat）判定する。
func checkGit(path string) (gitState, string) {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return gitNone, ""
		}
		return gitForeign, "確かめられない"
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return gitForeign, "シンボリックリンク"
	case !fi.IsDir() && !fi.Mode().IsRegular():
		return gitForeign, "フォルダでもファイルでもない"
	case !ownedByMe(fi):
		return gitForeign, "ほかのユーザーのもの"
	case !fi.IsDir() && hardLinked(fi):
		return gitForeign, "ハードリンクが複数ある"
	}
	return gitMine, ""
}

// PlainGit は、root/.git が本物のフォルダか普通のファイル（シンボリックリンクではない）かを返す。
// 読み取り専用でマウントしてよいかの判定に使う。docker は -v のホスト側のリンクをたどるので、
// リンクの .git をマウントすると、リンク先がコンテナから読めてしまう（findRepoTop と同じ理由）。
func PlainGit(root string) bool {
	fi, err := os.Lstat(filepath.Join(root, ".git"))
	return err == nil && (fi.IsDir() || fi.Mode().IsRegular())
}

// hardLinked は、fi にハードリンクが複数あるかを返す。分からなければ true（安全側）。
func hardLinked(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return !ok || st.Nlink > 1
}

// getuid は os.Getuid。テストで、ほかのユーザーのものとみなさせるために差し替える。
var getuid = os.Getuid

// ownedByMe は、fi の持ち主が sigil を実行しているユーザーかを返す。分からなければ false（安全側）。
// テストで、リンクだけをほかのユーザーのものとみなさせるために差し替えられるよう、変数にする。
var ownedByMe = func(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == getuid()
}

// Workdir は、ホストの cwd に対応するコンテナ内の作業フォルダを返す。
// プロジェクトの外や、名前が前方一致するだけの別フォルダ（/src/app に対する /src/application）では、
// プロジェクトの最上位を返す。
func (p Project) Workdir(cwd string) string {
	if cwd == p.Root {
		return p.ContainerPath
	}
	if rest, ok := strings.CutPrefix(cwd, p.Root+"/"); ok {
		return p.ContainerPath + "/" + rest
	}
	return p.ContainerPath
}
