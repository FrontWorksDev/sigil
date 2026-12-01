package project

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestContainerNameVectors(t *testing.T) {
	cases := map[string]string{
		"/tmp/t/home/proj":    "sigil-proj-33bf5961",
		"/tmp/t/home/my proj": "sigil-my-proj-42cb34c6",
	}
	for root, want := range cases {
		if got := New(root).ContainerName; got != want {
			t.Errorf("New(%q).ContainerName = %q, want %q", root, got, want)
		}
	}
}

func TestSafeName(t *testing.T) {
	if got := SafeName(strings.Repeat("a", 50)); got != strings.Repeat("a", 40) {
		t.Errorf("40 バイトに切り詰められない: %q", got)
	}
	// 1 文字 3 バイトなので、バイトごとに置き換わる（シェル版の tr -c と同じ）
	if got := SafeName("日本"); got != "------" {
		t.Errorf("SafeName(日本) = %q", got)
	}
	if got := SafeName("a.b_c-d e:f,g"); got != "a.b_c-d-e-f-g" {
		t.Errorf("SafeName = %q", got)
	}
}

func TestContainerPath(t *testing.T) {
	cases := map[string]string{
		"/x/my proj": "/workspace/my proj",
		"/x/日本語":     "/workspace/日本語",
		"/x/a:b":     "/workspace/a-b",
		"/x/a,b":     "/workspace/a-b",
	}
	for root, want := range cases {
		if got := New(root).ContainerPath; got != want {
			t.Errorf("New(%q).ContainerPath = %q, want %q", root, got, want)
		}
	}
}

func TestWorkdir(t *testing.T) {
	p := New("/src/app")
	cases := map[string]string{
		"/src/app":         "/workspace/app",
		"/src/app/web/src": "/workspace/app/web/src",
		"/src/application": "/workspace/app",
		"/elsewhere":       "/workspace/app",
	}
	for cwd, want := range cases {
		if got := p.Workdir(cwd); got != want {
			t.Errorf("Workdir(%q) = %q, want %q", cwd, got, want)
		}
	}
}

func TestCheckSafe(t *testing.T) {
	home := "/Users/k"
	for _, root := range []string{"/", "/Users", "/home", "/Users/k"} {
		if err := CheckSafe(root, home); err == nil {
			t.Errorf("CheckSafe(%q) が通ってしまう", root)
		}
	}
	// ホームを含むフォルダ
	if err := CheckSafe("/data", "/data/users/k"); err == nil {
		t.Error("ホームを含むフォルダが通ってしまう")
	}
	for _, root := range []string{"/Users/k/x", "/Users/kk", "/tmp/p", "/Users/k/src/.config-tools"} {
		if err := CheckSafe(root, home); err != nil {
			t.Errorf("CheckSafe(%q) = %v", root, err)
		}
	}
}

func TestCheckSafeHomeWithTrailingSlash(t *testing.T) {
	err := CheckSafe("/Users/k", "/Users/k/")
	if err == nil || !strings.Contains(err.Error(), "全体はマウントできません") {
		t.Errorf("CheckSafe = %v", err)
	}
}

func TestResolveRejectsColonInPath(t *testing.T) {
	// docker の -v は ":" で区切るので、ホスト側のパスに ":" があると正しくマウントできない
	base := realTemp(t)
	for _, rel := range []string{"a:b/proj", "proj:x"} {
		dir := filepath.Join(base, rel)
		mustMkdir(t, filepath.Join(dir, ".git"))
		_, err := Resolve(dir, "/nonexistent-home", nil)
		if err == nil || !strings.Contains(err.Error(), `":"`) {
			t.Errorf("%s: err = %v", rel, err)
		}
	}
}

func TestCheckSafeIgnoresCase(t *testing.T) {
	// macOS の APFS は大文字小文字を区別しないので、/users/k は /Users/k と同じ場所
	for _, root := range []string{"/users", "/USERS", "/users/k", "/Users/K", "/HOME"} {
		if err := CheckSafe(root, "/Users/k"); err == nil {
			t.Errorf("CheckSafe(%q) が通ってしまう", root)
		}
	}
}

func TestCheckSafeSensitiveDirs(t *testing.T) {
	home := "/Users/k"
	for _, root := range []string{
		"/Users/k/.ssh", "/Users/k/.aws/x", "/Users/k/.gnupg", "/Users/k/.docker",
		"/Users/k/.config", "/Users/k/.config/nvim", "/Users/k/Library/Application Support/x",
		"/Users/k/.CONFIG",
	} {
		if err := CheckSafe(root, home); err == nil {
			t.Errorf("CheckSafe(%q) が通ってしまう", root)
		}
	}
	// 追加で渡した場所（sigil の状態フォルダなど）の中も、それを含むフォルダも拒否する
	extra := "/data/state/sigil"
	for _, root := range []string{"/data/state/sigil/approved", "/data/state", "/data"} {
		if err := CheckSafe(root, home, extra); err == nil {
			t.Errorf("CheckSafe(%q, extra) が通ってしまう", root)
		}
	}
	if err := CheckSafe("/data/other", home, extra); err != nil {
		t.Errorf("CheckSafe(/data/other) = %v", err)
	}
}

func TestCheckSafeFollowsSensitiveSymlinks(t *testing.T) {
	// dotfiles を ~/src/dotfiles に置き、~/.config や守る場所をそこへのリンクにしている場合。
	// 実体を含むフォルダ（~/src/dotfiles）も、秘密情報を含む場所として拒否する
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	for _, d := range []string{filepath.Join(dot, "config"), filepath.Join(dot, "state"), filepath.Join(home, "src", "app")} {
		mustMkdir(t, d)
	}
	if err := os.Symlink(filepath.Join(dot, "config"), filepath.Join(home, ".config")); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(home, ".state-link")
	if err := os.Symlink(filepath.Join(dot, "state"), extra); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{dot, filepath.Join(dot, "config"), filepath.Join(dot, "config", "gh")} {
		if err := CheckSafe(root, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
			t.Errorf("CheckSafe(%q) = %v", root, err)
		}
	}
	// ~/.config を外しても、extra のリンクの実体を含むフォルダは拒否する
	if err := os.Remove(filepath.Join(home, ".config")); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(dot, home, extra); err == nil {
		t.Error("extra のリンクの実体を含むフォルダが通ってしまう")
	}
	// 関係のないフォルダは通す
	if err := CheckSafe(filepath.Join(home, "src", "app"), home, extra); err != nil {
		t.Errorf("app = %v", err)
	}
}

func TestResolveRejectsCaseVariantOfHome(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "Home")
	mustMkdir(t, home)
	lower := filepath.Join(base, "home") // 大文字小文字を区別しないファイルシステムでは同じ場所
	if _, err := Resolve(lower, home, nil); err == nil {
		t.Error("大文字小文字を変えたホームが通ってしまう")
	}
}

func TestResolveRejectsFolderOfRepos(t *testing.T) {
	base := realTemp(t)
	mustMkdir(t, filepath.Join(base, "src", "repo-a", ".git"))
	mustMkdir(t, filepath.Join(base, "src", "notes"))
	_, err := Resolve(filepath.Join(base, "src"), "/nonexistent-home", nil)
	if err == nil || !strings.Contains(err.Error(), "repo-a") {
		t.Errorf("git ではないフォルダの中のリポジトリを拒否しない: %v", err)
	}
	// git リポジトリの中なら、入れ子のリポジトリがあっても使える（モノレポなど）
	mustMkdir(t, filepath.Join(base, "src", ".git"))
	if _, err := Resolve(filepath.Join(base, "src"), "/nonexistent-home", nil); err != nil {
		t.Errorf("git リポジトリなのに拒否した: %v", err)
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Resolve は上の階層の .git も見るので、一時フォルダの上に .git があると前提が崩れる
	// （TMPDIR をリポジトリの中にした環境など）。分かりにくい失敗にせず、理由を出して飛ばす
	if top, ok, _, _ := findRepoTop(d); ok {
		t.Skipf("一時フォルダ %s の上に .git（%s）があるので、このテストは実行できません", d, top)
	}
	return d
}

func TestResolveFollowsSymlinks(t *testing.T) {
	base := realTemp(t)
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	p, err := Resolve(filepath.Join(link, "sub"), "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != filepath.Join(real, "sub") {
		t.Errorf("Root = %q", p.Root)
	}
}

// リポジトリの中のどこで実行しても、.git のある最上位がプロジェクトになる。
func TestResolveFindsRepoTop(t *testing.T) {
	base := realTemp(t)
	proj := filepath.Join(base, "proj")
	sub := filepath.Join(proj, "web", "src")
	mustMkdir(t, sub)
	mustMkdir(t, filepath.Join(proj, ".git", "hooks"))
	for _, cwd := range []string{proj, sub, filepath.Join(proj, ".git", "hooks")} {
		p, err := Resolve(cwd, "/nonexistent-home", nil)
		if err != nil {
			t.Fatalf("%s: %v", cwd, err)
		}
		if p.Root != proj {
			t.Errorf("%s: Root = %q, want %q", cwd, p.Root, proj)
		}
	}
}

// .git がファイル（git worktree、サブモジュール）でも、それがある場所を最上位にする。
// 近いほうが勝つので、サブモジュールの中ではサブモジュールがプロジェクトになる（git と同じ）。
func TestResolveGitFileAndNearestWins(t *testing.T) {
	base := realTemp(t)
	proj := filepath.Join(base, "proj")
	mod := filepath.Join(proj, "mod")
	mustMkdir(t, filepath.Join(proj, ".git"))
	mustMkdir(t, filepath.Join(mod, "x"))
	if err := os.WriteFile(filepath.Join(mod, ".git"), []byte("gitdir: ../.git/modules/mod\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Resolve(filepath.Join(mod, "x"), "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != mod {
		t.Errorf("Root = %q, want %q", p.Root, mod)
	}
}

// 回帰テスト（issue #24 の設計段階のセキュリティレビュー）: 以前は git rev-parse --show-toplevel の
// 結果をプロジェクトにしていたので、コンテナのコードが .git/config に core.worktree を書くと、
// 次の sigil で、ほかのプロジェクトを含む任意のフォルダを書き込み可能でマウントさせられた。
// git を呼ばず、.git のある場所で決めるので、.git の中身には左右されない。
func TestResolveIgnoresGitConfig(t *testing.T) {
	base := realTemp(t)
	proj := filepath.Join(base, "src", "proj")
	other := filepath.Join(base, "src")
	mustMkdir(t, filepath.Join(proj, ".git"))
	cfg := "[core]\n\tworktree = " + other + "\n"
	if err := os.WriteFile(filepath.Join(proj, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	// .git がファイルで、ほかの場所を指していても同じ
	wt := filepath.Join(base, "src", "wt")
	mustMkdir(t, wt)
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(proj, ".git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{proj, wt} {
		p, err := Resolve(dir, "/nonexistent-home", nil)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if p.Root != dir {
			t.Errorf("Root = %q, want %q", p.Root, dir)
		}
	}
}

// ほかのユーザーが作った .git は使わず、cwd をプロジェクトにする（git の safe.directory と同じ考え）。
// /Users/Shared や /private/tmp のような、誰でも書けるフォルダに .git を置かれると、
// その下で sigil を実行したときに、フォルダ全体を書き込み可能でマウントさせられるため。
func TestResolveIgnoresForeignOwnedGit(t *testing.T) {
	base := realTemp(t)
	shared := filepath.Join(base, "shared")
	mine := filepath.Join(shared, "myproj")
	mustMkdir(t, filepath.Join(shared, ".git"))
	mustMkdir(t, mine)
	old := getuid
	getuid = func() int { return os.Getuid() + 1 }
	defer func() { getuid = old }()
	p, err := Resolve(mine, "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != mine {
		t.Errorf("Root = %q, want %q", p.Root, mine)
	}
	// .git の中で実行したときも同じ
	if top, ok, _, _ := findRepoTop(filepath.Join(shared, ".git")); ok || top != filepath.Join(shared, ".git") {
		t.Errorf("findRepoTop(.git の中) = (%q, %v)", top, ok)
	}
}

// ほかのユーザーが置いた .git のリンクは、先が自分のものでも使わない（自動のセキュリティレビューの指摘）。
// リンク先だけを見ると、/Users/Shared/.git を自分のリポジトリの .git へのリンクにされたとき、通ってしまうため。
func TestResolveIgnoresForeignGitLink(t *testing.T) {
	base := realTemp(t)
	shared := filepath.Join(base, "shared")
	mine := filepath.Join(shared, "myproj")
	repo := filepath.Join(base, "repo")
	mustMkdir(t, filepath.Join(repo, ".git"))
	mustMkdir(t, mine)
	if err := os.Symlink(filepath.Join(repo, ".git"), filepath.Join(shared, ".git")); err != nil {
		t.Fatal(err)
	}
	// リンクそのものだけを、ほかのユーザーのものとみなす（テストでは chown できないため）
	old := ownedByMe
	ownedByMe = func(fi os.FileInfo) bool { return fi.Mode()&os.ModeSymlink == 0 && old(fi) }
	defer func() { ownedByMe = old }()
	p, err := Resolve(mine, "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != mine {
		t.Errorf("Root = %q, want %q", p.Root, mine)
	}
}

// シンボリックリンクの .git は、先が何であっても使わず、cwd をプロジェクトにする（/code-review の指摘）。
// docker は -v のホスト側のリンクをたどるので、<root>/.git を読み取り専用でマウントすると、リンク先（~/.ssh など）が
// コンテナから読める。リンクはコンテナのコードがサブフォルダに作れる。先のないリンクも同じ（消されても上に広がらない）。
func TestResolveIgnoresGitSymlink(t *testing.T) {
	base := realTemp(t)
	other := filepath.Join(base, "other")
	mustMkdir(t, filepath.Join(other, ".git"))
	for name, target := range map[string]string{
		"自分の .git": filepath.Join(other, ".git"),
		"自分のフォルダ":  other,
		"ルート":      "/",
		"先のないリンク":  filepath.Join(base, "nowhere"),
	} {
		proj := filepath.Join(base, "proj-"+strconv.Itoa(len(target)))
		sub := filepath.Join(proj, "sub")
		mustMkdir(t, filepath.Join(proj, ".git"))
		mustMkdir(t, sub)
		link := filepath.Join(sub, ".git")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		p, err := Resolve(sub, "/nonexistent-home", nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Root != sub || p.IgnoredGit != link || p.IgnoredGitReason != "シンボリックリンク" {
			t.Errorf("%s: Root = %q, IgnoredGit = %q (%q)", name, p.Root, p.IgnoredGit, p.IgnoredGitReason)
		}
		if PlainGit(sub) {
			t.Errorf("%s: PlainGit がリンクを本物の .git とみなした", name)
		}
	}
}

// PlainGit は、本物のフォルダかファイルの .git だけを true にする（読み取り専用でマウントしてよいもの）。
func TestPlainGit(t *testing.T) {
	base := realTemp(t)
	dir := filepath.Join(base, "dir")
	file := filepath.Join(base, "file")
	none := filepath.Join(base, "none")
	mustMkdir(t, filepath.Join(dir, ".git"))
	mustMkdir(t, file)
	mustMkdir(t, none)
	if err := os.WriteFile(filepath.Join(file, ".git"), []byte("gitdir: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !PlainGit(dir) || !PlainGit(file) || PlainGit(none) {
		t.Errorf("dir = %v, file = %v, none = %v", PlainGit(dir), PlainGit(file), PlainGit(none))
	}
}

// .git を置いたフォルダがほかのユーザーのものなら、.git が自分のものでも使わない（独立したセキュリティレビューの指摘）。
// macOS ではほかのユーザーのファイルにもハードリンクを作れるので、/Users/Shared/.git として自分のファイルへの
// ハードリンクを置かれると、.git の持ち主の確かめだけでは通ってしまうため。
func TestResolveIgnoresGitInForeignFolder(t *testing.T) {
	base := realTemp(t)
	shared := filepath.Join(base, "shared")
	mine := filepath.Join(shared, "myproj")
	mustMkdir(t, filepath.Join(shared, ".git"))
	mustMkdir(t, mine)
	// フォルダ shared だけを、ほかのユーザーのものとみなす（テストでは chown できないため）
	old := ownedByMe
	ownedByMe = func(fi os.FileInfo) bool { return !(fi.IsDir() && fi.Name() == "shared") && old(fi) }
	defer func() { ownedByMe = old }()
	p, err := Resolve(mine, "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != mine {
		t.Errorf("Root = %q, want %q", p.Root, mine)
	}
	// .git の中で実行したときも同じ
	in := filepath.Join(shared, ".git")
	if top, ok, _, _ := findRepoTop(in); ok || top != in {
		t.Errorf("findRepoTop(.git の中) = (%q, %v)", top, ok)
	}
}

// ハードリンクが複数ある .git ファイルは使わない。ほかのユーザーが、自分のファイルへのハードリンクを
// .git として置いた場合に当たる（git が作る .git ファイルをハードリンクする正当な理由はない）。
func TestResolveIgnoresHardLinkedGitFile(t *testing.T) {
	base := realTemp(t)
	proj := filepath.Join(base, "proj")
	sub := filepath.Join(proj, "sub")
	mustMkdir(t, filepath.Join(proj, ".git"))
	mustMkdir(t, sub)
	victim := filepath.Join(base, "victim")
	if err := os.WriteFile(victim, []byte("gitdir: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, filepath.Join(sub, ".git")); err != nil {
		t.Fatal(err)
	}
	p, err := Resolve(sub, "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 上の proj まで広がらず、cwd にとどまる
	if p.Root != sub {
		t.Errorf("Root = %q, want %q", p.Root, sub)
	}
}

func TestResolveRejectsHome(t *testing.T) {
	home := realTemp(t)
	if _, err := Resolve(home, home, nil); err == nil || !strings.Contains(err.Error(), "プロジェクトのフォルダで実行してください") {
		t.Errorf("ホームそのもの → %v", err)
	}
	if _, err := Resolve(filepath.Dir(home), home, nil); err == nil {
		t.Error("ホームを含むフォルダが通ってしまう")
	}
}

// 回帰テスト: 以前は git の出力の末尾の空白まで取り除いていて、"foo " の中で実行したのに、隣の "foo" が
// プロジェクトになった（sigil purge では "foo" のコンテナとボリュームを消してしまう）。
func TestResolveKeepsTrailingSpaceInRepoTop(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	spaced := filepath.Join(base, "foo ")
	for _, d := range []string{filepath.Join(base, "foo"), spaced} {
		if err := os.MkdirAll(filepath.Join(d, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Resolve(spaced, "/nonexistent-home", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != spaced {
		t.Errorf("Root = %q, want %q", p.Root, spaced)
	}
}

// ~/.config は実体のフォルダで、その中の nvim だけが dotfiles へのリンクの場合（設計書 23 章）。
// リンクの実体とその親をプロジェクトとして開くと、そこのコードがホストと全コンテナの Neovim の設定を
// 書き換えられるので、秘密情報を含む場所として拒否する。
func TestCheckSafeFollowsSymlinksInsideSensitiveDirs(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	for _, d := range []string{filepath.Join(dot, "nvim"), filepath.Join(home, "src", "app"), filepath.Join(home, ".config")} {
		mustMkdir(t, d)
	}
	if err := os.Symlink(filepath.Join(dot, "nvim"), filepath.Join(home, ".config", "nvim")); err != nil {
		t.Fatal(err)
	}
	// 壊れたリンクは飛ばす（ほかの判定を止めない）
	if err := os.Symlink(filepath.Join(home, "nowhere"), filepath.Join(home, ".config", "broken")); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{dot, filepath.Join(home, "src"), filepath.Join(dot, "nvim")} {
		if err := CheckSafe(root, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
			t.Errorf("CheckSafe(%q) = %v", root, err)
		}
	}
	if err := CheckSafe(filepath.Join(home, "src", "app"), home); err != nil {
		t.Errorf("app = %v", err)
	}
}

// 守る場所の中のリンクで拒否したときは、どのリンクのせいかをエラーに出す（設計書 23 章、コードレビュー）。
// ~/.config/x -> ~ のような広いリンクでは、すべてのプロジェクトが拒否されるので、直す場所が分からないと困る。
func TestCheckSafeNamesLinkInsideSensitiveDir(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	for _, d := range []string{filepath.Join(dot, "nvim"), filepath.Join(home, "src", "app"), filepath.Join(home, ".config")} {
		mustMkdir(t, d)
	}
	nvimLink := filepath.Join(home, ".config", "nvim")
	if err := os.Symlink(filepath.Join(dot, "nvim"), nvimLink); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(dot, home); err == nil || !strings.Contains(err.Error(), nvimLink) {
		t.Errorf("dotfiles: %v", err)
	}
	wide := filepath.Join(home, ".config", "src")
	if err := os.Symlink(filepath.Join(home, "src"), wide); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(filepath.Join(home, "src", "app"), home); err == nil || !strings.Contains(err.Error(), wide) {
		t.Errorf("広いリンク: %v", err)
	}
}

// stow などでファイルごとにリンクしている場合（~/.config/nvim は実体のフォルダで、中の init.lua が dotfiles への
// リンク）も、dotfiles を守る場所にする（設計書 23 章、/code-review）。
func TestCheckSafeFollowsPerFileLinksInConfig(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	for _, d := range []string{filepath.Join(dot, "nvim", "lua"), filepath.Join(home, ".config", "nvim", "lua"), filepath.Join(home, "src", "app")} {
		mustMkdir(t, d)
	}
	if err := os.WriteFile(filepath.Join(dot, "nvim", "lua", "x.lua"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".config", "nvim", "lua", "x.lua")
	if err := os.Symlink(filepath.Join(dot, "nvim", "lua", "x.lua"), link); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{dot, filepath.Join(home, "src")} {
		err := CheckSafe(root, home)
		if err == nil || !strings.Contains(err.Error(), "、"+link+" のリンクの先") {
			t.Errorf("CheckSafe(%q) = %v", root, err)
		}
	}
	if err := CheckSafe(filepath.Join(home, "src", "app"), home); err != nil {
		t.Errorf("app = %v", err)
	}
}

// リンクが数珠つなぎ（~/.config/nvim -> ~/src/dotfiles/nvim -> ~/store/nvim）のとき、途中のリンクの場所も守る。
// 守らないと、~/src/dotfiles を開いたコードが途中のリンクを張り替え、ホストと全コンテナの Neovim の設定を差し替えられる。
func TestCheckSafeProtectsIntermediateLinks(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	store := filepath.Join(home, "store")
	for _, d := range []string{dot, filepath.Join(store, "nvim"), filepath.Join(home, ".config"), filepath.Join(home, "src", "app")} {
		mustMkdir(t, d)
	}
	// 途中のリンクは相対パスで書く（相対のリンクも解決できること）
	if err := os.Symlink(filepath.Join("..", "..", "store", "nvim"), filepath.Join(dot, "nvim")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dot, "nvim"), filepath.Join(home, ".config", "nvim")); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{dot, store, filepath.Join(home, "src")} {
		if err := CheckSafe(root, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
			t.Errorf("CheckSafe(%q) = %v", root, err)
		}
	}
	if err := CheckSafe(filepath.Join(home, "src", "app"), home); err != nil {
		t.Errorf("app = %v", err)
	}
}

// 深く探すときの上限を使い切っても、守る場所の直下のリンクは必ず確かめる（セキュリティレビュー）。
// ~/.config の前のほうに大きなフォルダ（gcloud のログなど）があっても、後ろの nvim のリンクを見落とさない。
func TestCheckSafeDirectLinksIgnoreBudget(t *testing.T) {
	old := sensitiveLinkBudget
	sensitiveLinkBudget = 3
	t.Cleanup(func() { sensitiveLinkBudget = old })
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	big := filepath.Join(home, ".config", "aaa")
	for _, d := range []string{filepath.Join(dot, "nvim"), big} {
		mustMkdir(t, d)
	}
	for i := range 10 {
		mustMkdir(t, filepath.Join(big, strconv.Itoa(i)))
	}
	if err := os.Symlink(filepath.Join(dot, "nvim"), filepath.Join(home, ".config", "zzz")); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(dot, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
		t.Errorf("CheckSafe = %v", err)
	}
}

// リンクの先のパスの途中のフォルダがリンク（~/src/dotfiles/linkdir -> ~/store）でも、そのリンクの場所を守る。
// 守らないと、~/src/dotfiles を開いたコードが linkdir を張り替え、Neovim の設定を差し替えられる（セキュリティレビュー）。
func TestCheckSafeProtectsLinksInTargetPath(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	store := filepath.Join(home, "store")
	for _, d := range []string{dot, filepath.Join(store, "nvim"), filepath.Join(home, ".config"), filepath.Join(home, "src", "app")} {
		mustMkdir(t, d)
	}
	if err := os.Symlink(store, filepath.Join(dot, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dot, "linkdir", "nvim"), filepath.Join(home, ".config", "nvim")); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(dot, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
		t.Errorf("CheckSafe(dot) = %v", err)
	}
	if err := CheckSafe(filepath.Join(home, "src", "app"), home); err != nil {
		t.Errorf("app = %v", err)
	}
}

// リンクの先がまだない（~/.config/nvim -> ~/src/dotfiles/nvim で、nvim がない）ときも、その場所を守る。
// 守らないと、~/src/dotfiles を開いたコードが nvim を作り、ホストの Neovim に読ませられる（セキュリティレビュー）。
func TestCheckSafeProtectsDanglingLinkTarget(t *testing.T) {
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	for _, d := range []string{dot, filepath.Join(home, ".config"), filepath.Join(home, "src", "app")} {
		mustMkdir(t, d)
	}
	if err := os.Symlink(filepath.Join(dot, "nvim"), filepath.Join(home, ".config", "nvim")); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(dot, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
		t.Errorf("CheckSafe(dot) = %v", err)
	}
	if err := CheckSafe(filepath.Join(home, "src", "app"), home); err != nil {
		t.Errorf("app = %v", err)
	}
}

// 深く探すときの上限は ~/.config の直下のフォルダごとに数える。前のほうの大きなフォルダで使い切って、
// ほかのフォルダの中のリンク（stow でファイルごとにリンクした nvim）を見落とさない（セキュリティレビュー）。
func TestCheckSafeBudgetPerConfigFolder(t *testing.T) {
	old := sensitiveLinkBudget
	sensitiveLinkBudget = 3
	t.Cleanup(func() { sensitiveLinkBudget = old })
	base := realTemp(t)
	home := filepath.Join(base, "home")
	dot := filepath.Join(home, "src", "dotfiles")
	big := filepath.Join(home, ".config", "aaa")
	for _, d := range []string{filepath.Join(dot, "nvim"), big, filepath.Join(home, ".config", "nvim", "lua")} {
		mustMkdir(t, d)
	}
	for i := range 10 {
		mustMkdir(t, filepath.Join(big, strconv.Itoa(i)))
	}
	if err := os.Symlink(filepath.Join(dot, "nvim"), filepath.Join(home, ".config", "nvim", "lua", "x")); err != nil {
		t.Fatal(err)
	}
	if err := CheckSafe(dot, home); err == nil || !strings.Contains(err.Error(), "秘密情報を含む場所") {
		t.Errorf("CheckSafe = %v", err)
	}
}
