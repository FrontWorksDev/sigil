package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// ---- プロジェクトごとのネットワーク（設計書 26 章） ----

func (e *testEnv) netName() string { return e.name() + "-net" }

// network は、プロジェクトごとのネットワークがあり、ラベル sigil.project が root であるよう偽の docker に設定する。
func (e *testEnv) network(root string) {
	e.runner.on("docker network ls --filter name="+e.netName()+" ", e.netName()+"\n", nil)
	e.runner.on("docker network inspect --format {{json .Labels}} "+e.netName(), labelsJSON(root), nil)
}

// indexOf は、prefix で始まる最初の呼び出しの位置を返す（なければ -1）。
func (e *testEnv) indexOf(prefix string) int {
	return slices.IndexFunc(e.runner.calls, func(c call) bool { return strings.HasPrefix(c.String(), prefix) })
}

// 作るときは、ラベル付きのネットワークを docker run の前に作り、そこに入れる。
func TestCreateUsesProjectNetwork(t *testing.T) {
	e := newEnv(t)
	if code := e.run(); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	creates := e.runner.find("docker network create")
	if len(creates) != 1 {
		t.Fatalf("network create = %v", e.runner.calls)
	}
	want := []string{"network", "create", "--driver", "bridge", "--label", "sigil.project=" + e.proj, e.netName()}
	if !slices.Equal(creates[0].args, want) {
		t.Errorf("network create = %q", creates[0].args)
	}
	createAt, runAt := e.indexOf("docker network create"), e.indexOf("docker run")
	if runAt < 0 || createAt > runAt {
		t.Errorf("docker run の前に作っていない: %v", e.runner.calls)
	}
	run := e.runner.find("docker run")[0].args
	if i := slices.Index(run, "--network"); i < 0 || run[i+1] != e.netName() {
		t.Errorf("docker run に --network %s がない: %v", e.netName(), run)
	}
}

// ラベルが合うネットワークがあれば、作らずに使う。
func TestCreateReusesOwnNetwork(t *testing.T) {
	e := newEnv(t)
	e.network(e.proj)
	if code := e.run(); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if len(e.runner.find("docker network create")) != 0 {
		t.Error("あるのに作った")
	}
	if len(e.runner.find("docker run")) != 1 {
		t.Error("docker run を呼んでいない")
	}
}

// ラベルの違うネットワークにはつながず、コンテナを作らない。
func TestCreateRejectsForeignNetwork(t *testing.T) {
	for _, root := range []string{"/other/proj", "", "SELF "} {
		e := newEnv(t)
		if root == "SELF " {
			root = e.proj + " "
		}
		e.network(root)
		if root == "" {
			e.runner.on("docker network inspect --format {{json .Labels}} "+e.netName(), "{}\n", nil)
		}
		if code := e.run(); code != 1 {
			t.Fatalf("ラベル %q: code = %d", root, code)
		}
		if len(e.runner.find("docker run")) != 0 {
			t.Errorf("ラベル %q: docker run を呼んだ", root)
		}
		if !strings.Contains(e.stderr.String(), "領域の結界が別のものと混ざっています") ||
			!strings.Contains(e.stderr.String(), "ネットワーク "+e.netName()+" は、このプロジェクトのために sigil が作ったものではありません") {
			t.Errorf("stderr = %s", e.stderr.String())
		}
	}
}

// 作れなければ、docker の文を（エスケープして）添えてエラーにし、コンテナを作らない。
func TestCreateNetworkFailure(t *testing.T) {
	e := newEnv(t)
	e.runner.onStderr("docker network create", "could not find an available, non-overlapping IPv4 address pool\x1b[2J", errors.New("exit status 1"))
	if code := e.run(); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker run")) != 0 {
		t.Error("docker run を呼んだ")
	}
	out := e.stderr.String()
	if !strings.Contains(out, "領域の結界を張れません") || !strings.Contains(out, "non-overlapping IPv4 address pool") {
		t.Errorf("stderr = %q", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("端末の制御文字がそのまま出ている: %q", out)
	}
}

// 承認を断ったプロジェクトのネットワークは作らない（ボリュームと同じく承認のあと）。
func TestNoNetworkWhenApprovalDeclined(t *testing.T) {
	e := newEnv(t)
	e.write(".sigil", "env FOO\n")
	e.tty = "n\n"
	e.run()
	if e.ttyOpened == 0 {
		t.Fatal("承認の画面を通っていない（テストの前提が崩れている）")
	}
	if len(e.runner.find("docker network create")) != 0 {
		t.Errorf("承認を断ったのにネットワークを作った: %v", e.runner.calls)
	}
}

// 既存のコンテナが、プロジェクトごとのネットワーク以外にもつながっていれば入らない。
func TestExistingContainerOnOtherNetworkRefused(t *testing.T) {
	for _, nets := range []string{"bridge", "bridge,NAME-net", "", "other-net"} {
		e := newEnv(t)
		e.containerWithLabels("running", curLayout, map[string]string{"networks": strings.ReplaceAll(nets, "NAME", e.name())})
		if code := e.run(); code != 1 {
			t.Fatalf("%q: code = %d", nets, code)
		}
		if len(e.execs) != 0 {
			t.Errorf("%q: 入った", nets)
		}
		if !strings.Contains(e.stderr.String(), "領域の結界が乱れています") || !strings.Contains(e.stderr.String(), "sigil stop") {
			t.Errorf("%q: stderr = %s", nets, e.stderr.String())
		}
	}
}

// 停止中でも、起動する前に確かめる。
func TestStoppedContainerOnOtherNetworkNotStarted(t *testing.T) {
	e := newEnv(t)
	e.containerWithLabels("exited", curLayout, map[string]string{"networks": "bridge," + e.name() + "-net"})
	if code := e.run(); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker start")) != 0 {
		t.Error("起動した")
	}
}

// プロジェクトごとのネットワークだけなら、今までどおり入る。
func TestExistingContainerOnProjectNetworkEnters(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	if code := e.run(); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if len(e.execs) != 1 {
		t.Error("入らない")
	}
}

// ---- sigil stop ----

// stop はコンテナを消したあとに、このプロジェクトのネットワークを消す。
func TestStopRemovesNetwork(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.network(e.proj)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	rmAt, netAt := e.indexOf("docker rm -f "+e.name()), e.indexOf("docker network rm "+e.netName())
	if rmAt < 0 || netAt < 0 || rmAt > netAt {
		t.Errorf("コンテナを消してからネットワークを消していない: %v", e.runner.calls)
	}
	inUseAt := e.indexOf("docker ps -a --filter network=" + e.netName())
	if inUseAt < 0 || inUseAt > netAt {
		t.Errorf("つながっているコンテナを確かめずに消した: %v", e.runner.calls)
	}
	if got := e.runner.find("docker network rm")[0].args; !slices.Equal(got, []string{"network", "rm", e.netName()}) {
		t.Errorf("network rm = %v", got)
	}
}

// コンテナがなくても、残っているネットワークは消す。
func TestStopMissingContainerRemovesNetwork(t *testing.T) {
	e := newEnv(t)
	e.network(e.proj)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker network rm")) != 1 {
		t.Errorf("消していない: %v", e.runner.calls)
	}
}

// 消さないとき: ない、ラベルが違う・ない、つながっているコンテナがある（停止中を含む）、確かめられない。
func TestStopKeepsNetwork(t *testing.T) {
	for _, tc := range []struct {
		desc  string
		setup func(e *testEnv)
	}{
		{"ネットワークがない", func(e *testEnv) {}},
		{"ラベルが違う", func(e *testEnv) { e.network("/other") }},
		{"ラベルの末尾の空白だけが違う", func(e *testEnv) { e.network(e.proj + " ") }},
		{"ラベルがない", func(e *testEnv) {
			e.network(e.proj)
			e.runner.on("docker network inspect --format {{json .Labels}} "+e.netName(), "{}\n", nil)
		}},
		{"停止中のコンテナがつながっている", func(e *testEnv) {
			e.network(e.proj)
			e.runner.on("docker ps -a --filter network=", e.netName()+"\n", nil)
		}},
		{"つながっているコンテナを確かめられない", func(e *testEnv) {
			e.network(e.proj)
			e.runner.on("docker ps -a --filter network=", "", errors.New("exit status 1"))
		}},
		{"ラベルを読めない", func(e *testEnv) {
			e.network(e.proj)
			e.runner.on("docker network inspect --format {{json .Labels}} "+e.netName(), "", errors.New("exit status 1"))
		}},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			e := newEnv(t)
			e.container("running", curLayout)
			tc.setup(e)
			if code := e.run("stop"); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
			}
			if len(e.runner.find("docker network rm")) != 0 {
				t.Errorf("消した: %v", e.runner.calls)
			}
			if strings.Contains(e.stderr.String(), "ネットワーク") {
				t.Errorf("stop で知らせた: %s", e.stderr.String())
			}
		})
	}
}

// network rm が失敗しても、stop は成功する（目的は果たしている）。
func TestStopNetworkRemoveFailureIsQuiet(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.network(e.proj)
	e.runner.on("docker network rm", "", errors.New("exit status 1"))
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "解除しました") || strings.Contains(e.stderr.String(), "ネットワーク") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// ---- sigil purge ----

func TestPurgeRemovesNetwork(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.allVolumes()
	e.network(e.proj)
	e.tty = "y\n"
	if code := e.run("purge"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	rmAt, netAt := e.indexOf("docker rm -f "+e.name()), e.indexOf("docker network rm "+e.netName())
	if rmAt < 0 || netAt < 0 || rmAt > netAt {
		t.Errorf("コンテナを消してからネットワークを消していない: %v", e.runner.calls)
	}
	// 確認の一覧にはネットワークを出さない（中身がないため）
	if strings.Contains(e.stderr.String(), e.netName()) {
		t.Errorf("一覧にネットワークを出した: %s", e.stderr.String())
	}
}

// 断ったとき・端末がないときは、ネットワークも消さない。
func TestPurgeDeclinedKeepsNetwork(t *testing.T) {
	for _, tc := range []struct {
		tty    string
		ttyErr error
	}{{"n\n", nil}, {"", errors.New("device not configured")}} {
		e := newEnv(t)
		e.container("running", curLayout)
		e.network(e.proj)
		e.tty, e.ttyErr = tc.tty, tc.ttyErr
		e.run("purge")
		if len(e.runner.find("docker network rm")) != 0 {
			t.Errorf("tty %q: 消した", tc.tty)
		}
	}
}

// ほかに消すものがなくても、残っているネットワークは確かめずに消す。
func TestPurgeNothingRemovesLeftoverNetwork(t *testing.T) {
	e := newEnv(t)
	e.network(e.proj)
	if code := e.run("purge"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if e.ttyOpened != 0 {
		t.Error("ネットワークだけなのに確かめた")
	}
	if len(e.runner.find("docker network rm")) != 1 {
		t.Errorf("消していない: %v", e.runner.calls)
	}
}

// ラベルの違うネットワークは消さずに知らせる。
func TestPurgeWarnsForeignNetwork(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.network("/other")
	e.tty = "y\n"
	if code := e.run("purge"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker network rm")) != 0 {
		t.Error("消した")
	}
	if !strings.Contains(e.stderr.String(), "ネットワーク "+e.netName()+" は、このプロジェクトのものではないので消しません") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// purge でネットワークを消せなかったときは知らせる（浄化は止めない）。
func TestPurgeWarnsNetworkRemoveFailure(t *testing.T) {
	for _, tc := range []struct {
		desc  string
		setup func(e *testEnv)
	}{
		{"network rm が失敗", func(e *testEnv) { e.runner.on("docker network rm", "", errors.New("exit status 1")) }},
		{"つながっているコンテナがある", func(e *testEnv) { e.runner.on("docker ps -a --filter network=", e.netName()+"\n", nil) }},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			e := newEnv(t)
			e.container("running", curLayout)
			e.network(e.proj)
			tc.setup(e)
			e.tty = "y\n"
			if code := e.run("purge"); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
			}
			out := e.stderr.String()
			if !strings.Contains(out, "ネットワーク "+e.netName()+" を消せませんでした") || !strings.Contains(out, "浄化しました") {
				t.Errorf("stderr = %s", out)
			}
		})
	}
}

// ボリュームを消せずに止まっても、コンテナを消したあとならネットワークは消す。
func TestPurgeRemovesNetworkEvenIfVolumeRmFails(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.allVolumes()
	e.network(e.proj)
	e.runner.on("docker volume rm", "", errors.New("volume is in use"))
	e.tty = "y\n"
	if code := e.run("purge"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker network rm "+e.netName())) != 1 {
		t.Errorf("ネットワークを消していない: %v", e.runner.calls)
	}
}

// 停止中のコンテナのネットワークが消されていて起動できなければ、作り直しを案内する。
func TestStartFailureWithMissingNetworkHintsStop(t *testing.T) {
	e := newEnv(t)
	e.container("exited", curLayout)
	e.runner.on("docker start", "", errors.New("network not found"))
	if code := e.run(); code != 1 {
		t.Fatalf("code = %d", code)
	}
	out := e.stderr.String()
	if !strings.Contains(out, "ネットワーク "+e.netName()+"）が消されています") || !strings.Contains(out, "sigil stop") {
		t.Errorf("stderr = %s", out)
	}
}

// ネットワークがあるのに起動できないときは、今までどおりの文。
func TestStartFailureWithNetworkKeepsMessage(t *testing.T) {
	e := newEnv(t)
	e.container("exited", curLayout)
	e.network(e.proj)
	e.runner.on("docker start", "", errors.New("boom"))
	if code := e.run(); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if out := e.stderr.String(); !strings.Contains(out, "を起動できませんでした") || strings.Contains(out, "消されています") {
		t.Errorf("stderr = %s", out)
	}
}

// docker に問い合わせられないときは「結界を張れません」ではなく、ボリュームと同じ見出し。
func TestNetworkLookupFailureTitle(t *testing.T) {
	e := newEnv(t)
	e.runner.on("docker network ls", "", errors.New("Cannot connect to the Docker daemon"))
	if code := e.run(); code != 1 {
		t.Fatalf("code = %d", code)
	}
	out := e.stderr.String()
	if !strings.Contains(out, "領域の様子を確かめられません") || strings.Contains(out, "結界を張れません") {
		t.Errorf("stderr = %s", out)
	}
	if len(e.runner.find("docker run")) != 0 {
		t.Error("docker run を呼んだ")
	}
}
