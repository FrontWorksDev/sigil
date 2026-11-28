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
)

// Project は 1 つのプロジェクトと、それに対応するコンテナの情報。
type Project struct {
	Root          string // ホスト側の最上位フォルダ（シンボリックリンク解決済み）
	Name          string // フォルダ名
	Key           string // Root の SHA-256 の先頭 8 文字。承認記録のファイル名にも使う
	ContainerName string // sigil-<safe>-<key>
	ContainerPath string // /workspace/<フォルダ名>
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
	// sensitiveLinkBudget は、リンクを探すときに見る項目の数の上限。入るたびに走るので、大きなフォルダで遅くしない。
	// 上限を超えた先のリンクは見ない（判定を足すための確かめなので、見なければ今までと同じになるだけ）
	sensitiveLinkBudget = 5000
)

// sensitiveLinks は、ホームの下の守る場所（sensitiveInHome）の中にあるリンクと、その実体・途中のリンクの場所を返す。
// ~/.config は configLinkDepth まで、ほかは直下だけを見る（~/Library は大きく、深く見ると遅いため）。
// 探すときにリンクはたどらない。読めないもの（権限がない、壊れたリンク）は飛ばす。判定を足すための確かめで、
// 関係のない壊れたリンクで sigil を使えなくしないため。
func sensitiveLinks(home string) []linkedPlace {
	var out []linkedPlace
	budget := sensitiveLinkBudget
	for _, name := range sensitiveInHome {
		dir := filepath.Join(home, name)
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			dir = r
		}
		depth := 0
		if name == ".config" {
			depth = configLinkDepth - 1
		}
		collectLinks(dir, filepath.Join(home, name), depth, &budget, &out)
	}
	return out
}

// collectLinks は dir の中のリンクを集める。shown はエラーに出す、ホームから書いた形のパス。
// depth が残っていれば、実体のフォルダ（リンクではないもの）にだけ降りる。
func collectLinks(dir, shown string, depth int, budget *int, out *[]linkedPlace) {
	// 途中で読めなくなっても、読めた分は確かめる（読めた分を捨てると、そこにある dotfiles のリンクを見落とす）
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

// linkChain は、リンク p を 1 段ずつたどり、途中のリンクの場所と、最後の実体を返す（link は shown）。
// 最後の実体だけを守ると、途中のリンク（~/src/dotfiles/nvim -> ~/store/nvim など）が開けるフォルダにあれば、
// そこのコードに張り替えられてしまう。p がリンクでなければ、その実体だけを返す。
func linkChain(p, shown string) []linkedPlace {
	var out []linkedPlace
	cur := p
	for range 40 { // 循環するリンクで止まらなくならないように
		t, err := os.Readlink(cur)
		if err != nil {
			break
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(filepath.Dir(cur), t)
		}
		fi, err := os.Lstat(t)
		if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
			break
		}
		// 途中のリンクの場所。親のフォルダはリンクを解決した形にし、root（解決済み）と比べられるようにする
		loc := t
		if d, err := filepath.EvalSymlinks(filepath.Dir(t)); err == nil {
			loc = filepath.Join(d, filepath.Base(t))
		}
		out = append(out, linkedPlace{loc, shown})
		cur = t
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		out = append(out, linkedPlace{r, shown})
	}
	return out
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

// Resolve は cwd からプロジェクトを特定する。
// gitTop は dir を含む git リポジトリの最上位を返す。失敗したら cwd をプロジェクトにする。
// extra は CheckSafe に渡す、ほかに守る場所。
func Resolve(cwd, home string, extra []string, gitTop func(dir string) (string, error)) (Project, error) {
	cwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return Project{}, err
	}
	// ホームがシンボリックリンク経由でも比べられるように解決する（存在しなければそのまま）
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}

	root := cwd
	isRepo := false
	if top, err := gitTop(cwd); err == nil {
		// 取り除くのは git が付ける末尾の改行 1 つだけ。TrimSpace だと "foo " の中で実行したのに
		// 隣の "foo" がプロジェクトになり、sigil purge でそのコンテナとボリュームを消してしまう
		if top = strings.TrimSuffix(top, "\n"); top != "" {
			root, isRepo = top, true
		}
	}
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
	return New(root), nil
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
