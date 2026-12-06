package docker

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/runner"
)

type call struct {
	name  string
	args  []string
	env   []string // Opts.Env
	stdin bool     // Opts.Stdin が渡されたか
}

// fakeRunner は呼ばれた argv を記録し、順に用意した応答を返す。
type fakeRunner struct {
	calls     []call
	responses []response
}

type response struct {
	stdout string
	err    error
}

func (f *fakeRunner) Run(name string, args []string, o runner.Opts) error {
	f.calls = append(f.calls, call{name, append([]string(nil), args...), append([]string(nil), o.Env...), o.Stdin != nil})
	if len(f.responses) == 0 {
		return nil
	}
	r := f.responses[0]
	f.responses = f.responses[1:]
	if o.Stdout != nil {
		io.WriteString(o.Stdout, r.stdout)
	}
	return r.err
}

func TestInspectFailureIsNotTreatedAsExisting(t *testing.T) {
	// 回帰テスト: docker が失敗しても空行を出力することがある（シェル版で inspect が実際にそうだった）。
	// 出力ではなく終了コードで判定し、失敗は「存在する」とも「ない」ともせず、エラーにする。
	// （「ない」とすると、Docker Desktop が止まっているときに sigil stop が嘘の「ありません」を出す）
	f := &fakeRunner{responses: []response{{stdout: "\n", err: errors.New("exit status 1")}}}
	st, _, err := Client{R: f}.Inspect("sigil-x-1")
	if err == nil {
		t.Fatalf("エラーにならない（状態 %v）", st)
	}
	if !strings.Contains(err.Error(), "Docker Desktop") {
		t.Errorf("案内がない: %v", err)
	}
}

func TestInspectStates(t *testing.T) {
	cases := []struct {
		out        string
		wantState  State
		wantLayout string
	}{
		{"", Missing, ""},
		{"\n", Missing, ""},
		{"sigil-x-1\trunning\t2\n", Running, "2"},
		{"sigil-x-1\texited\t2\n", Stopped, "2"},
		{"sigil-x-1\tcreated\t2\n", Stopped, "2"},
		{"sigil-x-1\trunning\t\n", Running, ""},
		// name フィルタは部分一致なので、名前が完全に一致する行だけを見る
		{"sigil-x-1-old\trunning\t2\n", Missing, ""},
		{"sigil-x-1-old\trunning\t2\nsigil-x-1\texited\t\n", Stopped, ""},
	}
	for _, tc := range cases {
		f := &fakeRunner{responses: []response{{stdout: tc.out}}}
		st, layout, err := Client{R: f}.Inspect("sigil-x-1")
		if err != nil {
			t.Fatal(err)
		}
		if st != tc.wantState || layout != tc.wantLayout {
			t.Errorf("%q → %v %q", tc.out, st, layout)
		}
	}
}

func TestInspectArgs(t *testing.T) {
	f := &fakeRunner{}
	Client{R: f}.Inspect("c")
	want := []string{"ps", "-a", "--filter", "name=c", "--format", "{{.Names}}\t{{.State}}\t{{.Label \"sigil.layout\"}}\t{{.Label \"sigil.claude\"}}\t{{.Label \"sigil.git\"}}\t{{.Networks}}"}
	if f.calls[0].name != "docker" || !reflect.DeepEqual(f.calls[0].args, want) {
		t.Errorf("argv = %v", f.calls[0])
	}
}

func TestReadOnlyMounts(t *testing.T) {
	label := `[{"host":"/h/lib","container":"/workspace/lib"}]`
	labelsJSON := `{"sigil.layout":"2","sigil.ro":` + strconvQuote(label) + "}\n"
	f := &fakeRunner{responses: []response{
		{stdout: labelsJSON},
		{stdout: `{"sigil.layout":"2"}` + "\n"},
		{stdout: "null\n"},
		{err: errors.New("no such container")},
		{stdout: ""},
		{stdout: `{"sigil.ro":"broken"}`},
	}}
	c := Client{R: f}
	ms, err := c.ReadOnlyMounts("c")
	if err != nil || len(ms) != 1 || ms[0].Host != "/h/lib" || ms[0].Container != "/workspace/lib" {
		t.Errorf("ラベルあり → %v, %v", ms, err)
	}
	want := []string{"container", "inspect", "--format", "{{json .Config.Labels}}", "c"}
	if !reflect.DeepEqual(f.calls[0].args, want) {
		t.Errorf("argv = %v", f.calls[0].args)
	}
	for _, name := range []string{"ラベルなし", "ラベルが null"} {
		if ms, err := c.ReadOnlyMounts("c"); err != nil || ms != nil {
			t.Errorf("%s → %v, %v", name, ms, err)
		}
	}
	// 確かめられないときはエラー（呼ぶ側は起動しない）
	for _, name := range []string{"docker の失敗", "空の出力", "壊れたラベル"} {
		if _, err := c.ReadOnlyMounts("c"); err == nil {
			t.Errorf("%s なのにエラーにならない", name)
		}
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestImageExists(t *testing.T) {
	f := &fakeRunner{responses: []response{{}, {err: errors.New("no such image")}}}
	c := Client{R: f}
	if !c.ImageExists("img") {
		t.Error("ある")
	}
	if c.ImageExists("img") {
		t.Error("ない")
	}
	if !reflect.DeepEqual(f.calls[0].args, []string{"image", "inspect", "img"}) {
		t.Errorf("argv = %v", f.calls[0].args)
	}
}

func TestRemove(t *testing.T) {
	f := &fakeRunner{responses: []response{{}, {err: errors.New("daemon down")}}}
	c := Client{R: f}
	if err := c.Remove("c"); err != nil {
		t.Errorf("Remove = %v", err)
	}
	if err := c.Remove("c"); err == nil {
		t.Error("失敗を返すはず")
	}
	if !reflect.DeepEqual(f.calls[0].args, []string{"rm", "-f", "c"}) {
		t.Errorf("argv = %v", f.calls[0].args)
	}
}

func TestCreateAndStart(t *testing.T) {
	f := &fakeRunner{}
	c := Client{R: f}
	s := sampleSpec()
	if err := c.Create(s); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.calls[0].args, RunArgs(s)) {
		t.Errorf("run argv = %v", f.calls[0].args)
	}
	if err := c.Start("c"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.calls[1].args, []string{"start", "c"}) {
		t.Errorf("start argv = %v", f.calls[1].args)
	}
}

func TestSetupWakaTimeSkipsWithoutKey(t *testing.T) {
	f := &fakeRunner{responses: []response{{err: errors.New("exit status 1")}}}
	if err := (Client{R: f}).SetupWakaTime("c"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 {
		t.Errorf("キーがないのに書き込もうとした: %v", f.calls)
	}
}

func TestSetupWakaTimeWritesFromContainerEnv(t *testing.T) {
	f := &fakeRunner{}
	if err := (Client{R: f}).SetupWakaTime("c"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"exec", "c", "sh", "-c", `[ -n "${WAKATIME_API_KEY:-}" ]`},
		{"exec", "c", "sh", "-c", `umask 077; printf "[settings]\napi_key = %s\n" "$WAKATIME_API_KEY" > "$HOME/.wakatime.cfg"`},
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls = %v", f.calls)
	}
	for i := range want {
		if !reflect.DeepEqual(f.calls[i].args, want[i]) {
			t.Errorf("call %d = %v", i, f.calls[i].args)
		}
		// キーの値はコンテナ内の環境変数から読む。ホストの argv に値は載らない
		for _, a := range f.calls[i].args {
			if strings.Contains(a, "WAKATIME_API_KEY=") {
				t.Errorf("argv に値がある: %s", a)
			}
		}
	}
}

// SecretEnv は argv ではなく Opts.Env で渡し、標準入力はつながない（issue #24）。
func TestCreatePassesSecretEnvInOpts(t *testing.T) {
	f := &fakeRunner{}
	s := sampleSpec()
	s.Envs = []string{"A"}
	s.SecretEnv = []string{"A=v"}
	if err := (Client{R: f}).Create(s); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %v", f.calls)
	}
	c := f.calls[0]
	if !reflect.DeepEqual(c.env, []string{"A=v"}) {
		t.Errorf("Env = %v", c.env)
	}
	if c.stdin {
		t.Error("docker run に標準入力を渡した")
	}
	hasE := false
	for i, a := range c.args {
		// 値は環境で渡す。argv（ps で見える）には載せない
		if a == "v" || strings.Contains(a, "A=v") {
			t.Errorf("argv に値がある: %v", c.args)
		}
		if a == "-e" && i+1 < len(c.args) && c.args[i+1] == "A" {
			hasE = true
		}
	}
	if !hasE {
		t.Errorf("-e A がない: %v", c.args)
	}
}

// Client のどの操作も、docker に標準入力を渡さない（issue #24。入力が要るのは docker build だけで、app が明示する）。
func TestClientNeverPassesStdin(t *testing.T) {
	f := &fakeRunner{}
	c := Client{R: f}
	c.Info("c")
	c.ImageExists("i")
	c.Start("c")
	c.Remove("c")
	c.SetupWakaTime("c")
	c.VolumeExists("v")
	c.VolumeProject("v")
	c.CreateVolume("v", "/p")
	c.RemoveVolumes([]string{"v"})
	c.ReadOnlyMounts("c")
	if len(f.calls) < 10 {
		t.Fatalf("呼び出しが足りない: %v", f.calls)
	}
	for _, call := range f.calls {
		if call.stdin {
			t.Errorf("標準入力を渡した: %v", call.args)
		}
	}
}

// 神託のパスも docker ps で一緒に読む（入るたびに container inspect を増やさない）。
func TestInfoClaudeShared(t *testing.T) {
	f := &fakeRunner{responses: []response{{stdout: "c\trunning\t4\t/x/claude\n"}}}
	info, err := Client{R: f}.Info("c")
	if err != nil || info.State != Running || info.Layout != "4" || info.ClaudeShared != "/x/claude" {
		t.Errorf("(%+v, %v)", info, err)
	}
}

// sigil.git も docker ps で一緒に読む（25 章）。ラベルのない古いコンテナでは空。
func TestInfoGitLabel(t *testing.T) {
	cases := map[string]string{
		"c\trunning\t5\t\t1\n":          "1",
		"c\trunning\t5\t/x/claude\t0\n": "0",
		"c\trunning\t5\t\t\n":           "",
		"c\trunning\t5\t/x/claude\n":    "",
	}
	for out, want := range cases {
		f := &fakeRunner{responses: []response{{stdout: out}}}
		info, err := Client{R: f}.Info("c")
		if err != nil || info.State != Running || info.Git != want {
			t.Errorf("%q → (%+v, %v)", out, info, err)
		}
	}
}

// つながっているネットワークも docker ps で一緒に読む（26 章）。
func TestInfoNetworks(t *testing.T) {
	cases := map[string]string{
		"c\trunning\t6\t\t1\tc-net\n":        "c-net",
		"c\trunning\t6\t\t1\tbridge,c-net\n": "bridge,c-net",
		"c\trunning\t6\t\t1\t\n":             "",
		"c\trunning\t5\t\t1\n":               "",
	}
	for out, want := range cases {
		f := &fakeRunner{responses: []response{{stdout: out}}}
		info, err := Client{R: f}.Info("c")
		if err != nil || info.State != Running || info.Git != "1" || info.Networks != want {
			t.Errorf("%q → (%+v, %v)", out, info, err)
		}
	}
}

func TestOnlyProjectNetwork(t *testing.T) {
	for nets, want := range map[string]bool{
		"c-net":          true,
		"":               false,
		"bridge":         false,
		"bridge,c-net":   false,
		"c-net,other":    false,
		"c-net-1a2b3c4d": false,
	} {
		if got := (Info{Networks: nets}).OnlyProjectNetwork("c"); got != want {
			t.Errorf("%q → %v, want %v", nets, got, want)
		}
	}
}

func TestHasReadOnlyMount(t *testing.T) {
	cases := []struct {
		out     string
		want    bool
		wantErr bool
	}{
		{`[{"Type":"bind","Destination":"/workspace/p","RW":true},{"Type":"bind","Destination":"/workspace/p/.git","RW":false}]`, true, false},
		{`[{"Type":"bind","Destination":"/workspace/p","RW":true}]`, false, false},
		{`[{"Type":"bind","Destination":"/workspace/p/.git","RW":true}]`, false, false},
		{`null`, false, false},
		{``, false, true},
	}
	for _, c := range cases {
		f := &fakeRunner{responses: []response{{stdout: c.out + "\n"}}}
		got, err := Client{R: f}.HasReadOnlyMount("c", "/workspace/p/.git")
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("%q → (%v, %v)", c.out, got, err)
		}
		want := []string{"container", "inspect", "--format", "{{json .Mounts}}", "c"}
		if !reflect.DeepEqual(f.calls[0].args, want) {
			t.Errorf("argv = %v", f.calls[0].args)
		}
	}
}
