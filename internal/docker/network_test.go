package docker

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestNetworkName(t *testing.T) {
	if got := NetworkName("sigil-proj-33bf5961"); got != "sigil-proj-33bf5961-net" {
		t.Errorf("NetworkName = %q", got)
	}
}

// docker run は、既定の bridge ではなく、プロジェクトごとのネットワークに入れる（設計書 26 章）。
func TestRunArgsProjectNetwork(t *testing.T) {
	s := sampleSpec()
	got := flagValues(RunArgs(s), "--network")
	if !reflect.DeepEqual(got, []string{s.Name + "-net"}) {
		t.Errorf("--network = %v", got)
	}
}

// name= の絞り込みは部分一致なので、名前が完全に一致する行だけを「ある」とする。
func TestNetworkExistsExactName(t *testing.T) {
	const name = "sigil-proj-33bf5961-net"
	for _, tc := range []struct {
		out  string
		want bool
	}{
		{"", false},
		{name + "-old\n", false},
		{"x-" + name + "\n", false},
		{"x\n" + name + "\n", true},
	} {
		f := &fakeRunner{responses: []response{{stdout: tc.out}}}
		got, err := Client{R: f}.NetworkExists(name)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("出力 %q: %v, want %v", tc.out, got, tc.want)
		}
		wantArgs := []string{"network", "ls", "--filter", "name=" + name, "--format", "{{.Name}}"}
		if !reflect.DeepEqual(f.calls[0].args, wantArgs) {
			t.Errorf("args = %v", f.calls[0].args)
		}
	}
}

func TestNetworkExistsDockerDown(t *testing.T) {
	f := &fakeRunner{responses: []response{{stdout: "\n", err: errors.New("exit status 1")}}}
	_, err := Client{R: f}.NetworkExists("n")
	if err == nil || !strings.Contains(err.Error(), "docker に接続できません") {
		t.Errorf("err = %v", err)
	}
}

// ラベルは余白を取り除かずに返す（ボリュームと同じ処理）。
func TestNetworkProjectExactBytes(t *testing.T) {
	for _, tc := range []struct {
		out     string
		want    string
		wantOK  bool
		wantErr bool
	}{
		{`{"sigil.project":"/p/a "}` + "\n", "/p/a ", true, false},
		{`{"sigil.project":"/p/a"}`, "/p/a", true, false},
		{"{}\n", "", false, false},
		{"null\n", "", false, false},
		{"not json", "", false, true},
	} {
		f := &fakeRunner{responses: []response{{stdout: tc.out}}}
		got, ok, err := Client{R: f}.NetworkProject("n")
		if (err != nil) != tc.wantErr {
			t.Errorf("出力 %q: err = %v", tc.out, err)
			continue
		}
		if err != nil && !strings.Contains(err.Error(), "ネットワーク n") {
			t.Errorf("err = %v", err)
		}
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("出力 %q: (%q, %v), want (%q, %v)", tc.out, got, ok, tc.want, tc.wantOK)
		}
		wantArgs := []string{"network", "inspect", "--format", "{{json .Labels}}", "n"}
		if !reflect.DeepEqual(f.calls[0].args, wantArgs) {
			t.Errorf("args = %v", f.calls[0].args)
		}
	}
}

// パスにカンマ・=・空白・改行があっても、ラベルは argv の 1 要素として渡る。
func TestCreateNetworkArgs(t *testing.T) {
	f := &fakeRunner{}
	root := "/x/a,b=c d\n日本"
	if err := (Client{R: f}).CreateNetwork("sigil-p-1-net", root); err != nil {
		t.Fatal(err)
	}
	want := []string{"network", "create", "--driver", "bridge", "--label", "sigil.project=" + root, "sigil-p-1-net"}
	if !reflect.DeepEqual(f.calls[0].args, want) {
		t.Errorf("args = %q", f.calls[0].args)
	}
}

const netRoot = "/Users/k/src/proj"

func netLabels(root string) string {
	return `{"sigil.project":"` + root + `"}` + "\n"
}

func TestEnsureNetwork(t *testing.T) {
	const name = "c-net"
	for _, tc := range []struct {
		desc      string
		responses []response
		wantCalls [][]string // 呼ばれた docker のサブコマンド（先頭 2 語）
		wantErr   string     // 空ならエラーなし
		foreign   bool
	}{
		{
			desc:      "なければラベル付きで作り、作ったあとにラベルを読む",
			responses: []response{{stdout: ""}, {}, {stdout: netLabels(netRoot)}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "create"}, {"network", "inspect"}},
		},
		{
			desc:      "ラベルが合えば作らずに使う",
			responses: []response{{stdout: name + "\n"}, {stdout: netLabels(netRoot)}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "inspect"}},
		},
		{
			desc:      "ラベルが違えば使わない",
			responses: []response{{stdout: name + "\n"}, {stdout: netLabels("/Users/k/src/other")}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "inspect"}},
			foreign:   true,
		},
		{
			desc:      "末尾の空白だけが違っても使わない",
			responses: []response{{stdout: name + "\n"}, {stdout: netLabels(netRoot + " ")}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "inspect"}},
			foreign:   true,
		},
		{
			desc:      "ラベルがなければ使わない",
			responses: []response{{stdout: name + "\n"}, {stdout: "{}\n"}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "inspect"}},
			foreign:   true,
		},
		{
			desc:      "docker に接続できなければ作らない",
			responses: []response{{err: errors.New("exit status 1")}},
			wantCalls: [][]string{{"network", "ls"}},
			wantErr:   "docker に接続できません",
		},
		{
			desc:      "同時に作られて create が失敗しても、確かめ直してラベルが合えば進む",
			responses: []response{{stdout: ""}, {err: errors.New("exit status 1")}, {stdout: name + "\n"}, {stdout: netLabels(netRoot)}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "create"}, {"network", "ls"}, {"network", "inspect"}},
		},
		{
			desc:      "同時に作られたものでも、ラベルが違えば使わない",
			responses: []response{{stdout: ""}, {err: errors.New("exit status 1")}, {stdout: name + "\n"}, {stdout: netLabels("/other")}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "create"}, {"network", "ls"}, {"network", "inspect"}},
			foreign:   true,
		},
		{
			desc:      "create が失敗し、確かめ直してもなければエラー",
			responses: []response{{stdout: ""}, {err: errors.New("exit status 1")}, {stdout: ""}},
			wantCalls: [][]string{{"network", "ls"}, {"network", "create"}, {"network", "ls"}},
			wantErr:   "ネットワーク c-net を作れません",
		},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			f := &fakeRunner{responses: tc.responses}
			err := Client{R: f}.EnsureNetwork("c", netRoot)
			var got [][]string
			for _, c := range f.calls {
				got = append(got, c.args[:2])
			}
			if !reflect.DeepEqual(got, tc.wantCalls) {
				t.Errorf("calls = %v, want %v", got, tc.wantCalls)
			}
			var fe *ForeignNetworkError
			switch {
			case tc.foreign:
				if !errors.As(err, &fe) || fe.Name != name {
					t.Errorf("err = %v, want ForeignNetworkError", err)
				}
			case tc.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("err = %v, want %q", err, tc.wantErr)
				}
			case err != nil:
				t.Errorf("err = %v", err)
			}
		})
	}
}

// 停止中のコンテナがつながっていても「使われている」とする（docker network rm は消してしまうため）。
// ネットワークの名前は完全一致で比べる（部分一致の絞り込みで、別のネットワークのコンテナが出ても使われていない）。
func TestNetworkInUse(t *testing.T) {
	for _, tc := range []struct {
		out  string
		want bool
	}{
		{"", false},
		{"\n", false},
		{"n\n", true},
		{"bridge,n\n", true},
		{"n-1a2b3c4d-net\n", false},
		{"x-n\nn-old\n", false},
		{"x-n\nother,n\n", true},
	} {
		f := &fakeRunner{responses: []response{{stdout: tc.out}}}
		got, err := Client{R: f}.NetworkInUse("n")
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("出力 %q: %v, want %v", tc.out, got, tc.want)
		}
		want := []string{"ps", "-a", "--filter", "network=n", "--format", "{{.Networks}}"}
		if !reflect.DeepEqual(f.calls[0].args, want) {
			t.Errorf("args = %v", f.calls[0].args)
		}
	}
	f := &fakeRunner{responses: []response{{err: errors.New("exit status 1")}}}
	if _, err := (Client{R: f}).NetworkInUse("n"); err == nil {
		t.Error("docker の失敗がエラーにならない")
	}
}

// -f を付けない。
func TestRemoveNetworkNoForce(t *testing.T) {
	f := &fakeRunner{}
	if err := (Client{R: f}).RemoveNetwork("n"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"network", "rm", "n"}; !reflect.DeepEqual(f.calls[0].args, want) {
		t.Errorf("args = %v", f.calls[0].args)
	}
	if slices.Contains(f.calls[0].args, "-f") {
		t.Error("-f がある")
	}
}
