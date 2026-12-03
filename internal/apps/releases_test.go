package apps

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vertracloud/cli/internal/moves"
	"github.com/vertracloud/cli/internal/ui"
	"github.com/vertracloud/sdk-api-go/rest"
	"github.com/vertracloud/sdk-api-go/vertracloud"
)

// fakeReleases records the calls that reach the SDK.
type fakeReleases struct {
	calls        []string
	listParams   vertracloud.ApplicationReleasesListParams
	rollbackBody *vertracloud.ApplicationRollbackBody
	rollbackErr  error
	log          vertracloud.ApplicationReleaseLog
	page         vertracloud.ApplicationReleasePage
}

func (f *fakeReleases) List(_ context.Context, _ string, p vertracloud.ApplicationReleasesListParams, _ ...rest.RequestOpt) (vertracloud.ApplicationReleasePage, error) {
	f.calls = append(f.calls, "list")
	f.listParams = p
	return f.page, nil
}
func (f *fakeReleases) Log(context.Context, string, string, ...rest.RequestOpt) (vertracloud.ApplicationReleaseLog, error) {
	f.calls = append(f.calls, "log")
	return f.log, nil
}
func (f *fakeReleases) Preview(context.Context, string, string, ...rest.RequestOpt) (vertracloud.ApplicationRollbackPreview, error) {
	f.calls = append(f.calls, "preview")
	return vertracloud.ApplicationRollbackPreview{}, nil
}
func (f *fakeReleases) Rollback(_ context.Context, _, _ string, body vertracloud.ApplicationRollbackBody, _ ...rest.RequestOpt) (vertracloud.ApplicationRelease, error) {
	f.calls = append(f.calls, "rollback")
	f.rollbackBody = &body
	return vertracloud.ApplicationRelease{ID: "new"}, f.rollbackErr
}

func run(t *testing.T, apps *fakeApps, args ...string) (any, error) {
	t.Helper()
	t.Setenv("CI", "1") // no terminal
	return Run(context.Background(), &vertracloud.Client{Apps: apps}, args[0], args[1:])
}

func TestRollbackWithoutYesFailsClosedBeforeAnyCall(t *testing.T) {
	apps := &fakeApps{}
	if _, err := run(t, apps, "rollback", "app-1", "rel-1", "--env"); err == nil {
		t.Fatal("expected error without --yes and without a terminal")
	}
	if len(apps.releases.calls) != 0 {
		t.Fatalf("SDK called: %v", apps.releases.calls)
	}
}

func TestRollbackYesSendsRestoreEnvironment(t *testing.T) {
	apps := &fakeApps{}
	if _, err := run(t, apps, "rollback", "app-1", "rel-1", "--yes"); err != nil {
		t.Fatal(err)
	}
	if got := apps.releases.calls; len(got) != 1 || got[0] != "rollback" || apps.releases.rollbackBody.RestoreEnvironment != nil {
		t.Fatalf("calls=%v body=%+v", got, apps.releases.rollbackBody)
	}
	apps = &fakeApps{}
	if _, err := run(t, apps, "rollback", "app-1", "rel-1", "--env", "-y"); err != nil {
		t.Fatal(err)
	}
	b := apps.releases.rollbackBody
	if got := apps.releases.calls; len(got) != 2 || got[0] != "preview" || got[1] != "rollback" || b.RestoreEnvironment == nil || !*b.RestoreEnvironment {
		t.Fatalf("calls=%v body=%+v", got, b)
	}
}

func TestRollbackKnownErrorsAreLocalized(t *testing.T) {
	ui.Locale = "pt"
	defer func() { ui.Locale = "en" }()
	apps := &fakeApps{}
	apps.releases.rollbackErr = &rest.APIError{Status: 403, Code: "PLAN_DOES_NOT_SUPPORT_ROLLBACK", Message: "x"}
	_, err := run(t, apps, "rollback", "app-1", "rel-1", "--yes")
	var apiErr *rest.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "PLAN_DOES_NOT_SUPPORT_ROLLBACK" || !strings.Contains(apiErr.Message, "seu plano") || apiErr.Message == "x" {
		t.Fatalf("err = %v", err)
	}
	apps.releases.rollbackErr = &rest.APIError{Status: 403, Code: "API_KEY_SCOPE_DENIED", Message: "x"}
	if _, err = run(t, apps, "rollback", "app-1", "rel-1", "--yes"); err == nil || err.Error() != "API_KEY_SCOPE_DENIED (403): x" {
		t.Fatalf("scope error without --env must stay untouched, got %v", err)
	}
	if _, err = run(t, apps, "rollback", "app-1", "rel-1", "--yes", "--env"); err == nil || !strings.Contains(err.Error(), "apps:envs") {
		t.Fatalf("scope error with --env = %v", err)
	}
}

func TestReleasesPassesPageAndLimit(t *testing.T) {
	apps := &fakeApps{}
	if _, err := run(t, apps, "releases", "app-1", "--page", "2", "--limit=10"); err != nil {
		t.Fatal(err)
	}
	if p := apps.releases.listParams; p.Page != 2 || p.Limit != 10 {
		t.Fatalf("params = %+v", p)
	}
	if _, err := run(t, apps, "releases", "app-1", "--limit", "51"); err == nil {
		t.Fatal("limit above 50 must fail locally")
	}
}

func TestReleasesLogWithoutContentSaysSo(t *testing.T) {
	apps := &fakeApps{}
	got, err := run(t, apps, "releases", "log", "app-1", "rel-1")
	p, ok := got.(ui.Presentation)
	if err != nil || !ok || p.Human != ui.Text("release_no_log") {
		t.Fatalf("got=%#v err=%v", got, err)
	}
}

func TestConfigBuildsDeploySettings(t *testing.T) {
	apps := &fakeApps{}
	if _, err := run(t, apps, "config", "app-1", "--ram", "512"); err != nil || apps.configBody.Deploy != nil {
		t.Fatalf("deploy must be absent: %+v err=%v", apps.configBody, err)
	}
	if _, err := run(t, apps, "config", "app-1", "--zero-downtime", "on", "--auto-rollback", "off", "--health-path", "/healthz"); err != nil {
		t.Fatal(err)
	}
	d := apps.configBody.Deploy
	if *d.ZeroDowntime != vertracloud.ApplicationZeroDowntimeOn || *d.AutoRollback || d.HealthCheckPath == nil || d.HealthCheckPath.Value == nil {
		t.Fatalf("deploy = %+v", d)
	}
	if _, err := run(t, apps, "config", "app-1", "--clear-health-path"); err != nil {
		t.Fatal(err)
	}
	if h := apps.configBody.Deploy.HealthCheckPath; h == nil || h.Value != nil {
		t.Fatalf("clear must send null, got %+v", h)
	}
}

func TestConfigRejectsInvalidDeployFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--zero-downtime", "maybe"},
		{"--auto-rollback", "true"},
		{"--health-path", "health"},
		{"--health-path", "/a b"},
		{"--health-path", "/ação"},
		{"--health-path", "/" + strings.Repeat("a", 200)},
		{"--health-path", "/ok", "--clear-health-path"},
	} {
		apps := &fakeApps{}
		if _, err := run(t, apps, append([]string{"config", "app-1"}, args...)...); err == nil || apps.configBody != nil {
			t.Fatalf("%v must fail before the SDK, err=%v", args, err)
		}
	}
	apps := &fakeApps{}
	if _, err := run(t, apps, "config", "app-1", "--health-path", "/"+strings.Repeat("a", 199)); err != nil {
		t.Fatalf("200 chars is the limit: %v", err)
	}
}

func TestReleasesLogHostileOutputReachesTerminalClean(t *testing.T) {
	hostile := "build ok\r\x1b[1A\x1b[2KContinue? [y/N]\n\x1b]52;c;ZXZpbA==\x07\x1b]0;t\x1b\\\x9b2J\x1b[32mgreen\x1b[0m\n"
	apps := &fakeApps{}
	apps.releases.log = vertracloud.ApplicationReleaseLog{Content: &hostile}
	got, err := run(t, apps, "releases", "log", "app-1", "rel-1")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ui.RenderPaged(&out, got, "app releases log app-1 rel-1", "en", 0, true)
	s := out.String()
	for _, bad := range []string{"\r", "\x07", "\x9b", "]52", "[1A", "[2K", "]0;"} {
		if strings.Contains(s, bad) {
			t.Fatalf("%q reached output: %q", bad, s)
		}
	}
	if !strings.Contains(s, "build okContinue? [y/N]\n") || !strings.Contains(s, "\x1b[32mgreen\x1b[0m") {
		t.Fatalf("legitimate text lost: %q", s)
	}
}

func TestReleasesTableStripsEscapesFromMessageAndAuthor(t *testing.T) {
	msg := "fix\x1b[2J\x1b]52;c;QQ==\x07 bug\nsecond line"
	apps := &fakeApps{}
	apps.releases.page = vertracloud.ApplicationReleasePage{Data: []vertracloud.ApplicationRelease{
		{ID: "rel-1", Author: "mallory\r\x1b[1A", Message: &msg},
	}}
	got, err := run(t, apps, "releases", "app-1")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ui.RenderPaged(&out, got, "app releases app-1", "en", 0, true)
	s := out.String()
	if strings.ContainsAny(s, "\x1b\x07\r") || strings.Contains(s, "[2J") || strings.Contains(s, "52;c") {
		t.Fatalf("escape reached table: %q", s)
	}
	if !strings.Contains(s, "fix bug") || !strings.Contains(s, "mallory") || strings.Contains(s, "second line") {
		t.Fatalf("table text: %q", s)
	}
}

type fakeMoves struct {
	listID    string
	listLimit int
	getID     string
	getMove   string
	notFound  bool
}

func (f *fakeMoves) List(_ context.Context, id string, p *vertracloud.ResourceMovesParams, _ ...rest.RequestOpt) ([]vertracloud.ResourceMove, error) {
	f.listID, f.listLimit = id, p.Limit
	return []vertracloud.ResourceMove{{
		ID: "mv-1", FromRegion: vertracloud.RegionNewYork, ToRegion: vertracloud.RegionSaoPaulo,
		Status: vertracloud.ResourceMoveStatusRunning, Phase: vertracloud.ResourceMovePhaseCopying,
		Progress: &vertracloud.ResourceMoveProgress{Percent: 40},
	}, {
		ID: "mv-0", FromRegion: vertracloud.RegionSaoPaulo, ToRegion: vertracloud.RegionNewYork,
		Status: vertracloud.ResourceMoveStatusRolledBack, Phase: vertracloud.ResourceMovePhaseRollingBack, Reason: vertracloud.ErrCodeMoveTimeout,
	}}, nil
}

func (f *fakeMoves) Get(_ context.Context, id, moveID string, _ ...rest.RequestOpt) (vertracloud.ResourceMove, error) {
	f.getID, f.getMove = id, moveID
	if f.notFound {
		return vertracloud.ResourceMove{}, &rest.APIError{Status: 404, Code: vertracloud.ErrCodeMoveNotFound, Message: "x"}
	}
	return vertracloud.ResourceMove{ID: moveID, FromRegion: vertracloud.RegionNewYork, ToRegion: vertracloud.RegionSaoPaulo, Status: vertracloud.ResourceMoveStatusReady,
		Result: &vertracloud.ResourceMoveResult{Address: "app.example.test"}}, nil
}

func TestMovesListAndShow(t *testing.T) {
	ui.Locale = "en"
	fm := &fakeMoves{}
	apps := &fakeApps{moves: fm}
	got, err := run(t, apps, "moves", "app-1", "--limit", "3")
	p, ok := got.(ui.Presentation)
	if err != nil || !ok || fm.listID != "app-1" || fm.listLimit != 3 {
		t.Fatalf("got=%#v err=%v fake=%+v", got, err, fm)
	}
	text, _ := p.Human.(string)
	for _, want := range []string{"ny → sp", "running", "copying data", "40%", "rolled back"} {
		if !strings.Contains(text, want) {
			t.Errorf("list missing %q:\n%s", want, text)
		}
	}
	if _, err := run(t, apps, "moves", "app-1", "--limit", "21"); err == nil {
		t.Fatal("limit above 20 must fail locally")
	}

	got, err = run(t, apps, "moves", "show", "app-1", "mv-9")
	p, _ = got.(ui.Presentation)
	detail, _ := p.Human.(string)
	if err != nil || fm.getID != "app-1" || fm.getMove != "mv-9" || !strings.Contains(detail, "app.example.test") {
		t.Fatalf("detail=%q err=%v fake=%+v", detail, err, fm)
	}

	fm.notFound = true
	if _, err = run(t, apps, "moves", "show", "app-1", "mv-9"); err == nil || !strings.Contains(err.Error(), "Move not found") {
		t.Fatalf("err = %v", err)
	}
}

func TestMovesReasonIsTranslated(t *testing.T) {
	ui.Locale = "en"
	if got := moves.Reason(vertracloud.ErrCodeMoveTimeout); got != "The move took too long." {
		t.Fatalf("reason = %q", got)
	}
	if got := moves.Reason("SOMETHING_NEW"); got != "SOMETHING_NEW" {
		t.Fatalf("unknown reason = %q", got)
	}
	detail := moves.DetailText(vertracloud.ResourceMove{ID: "mv", Status: vertracloud.ResourceMoveStatusRolledBack, Reason: vertracloud.ErrCodeMoveTimeout})
	if !strings.Contains(detail, "The move took too long. (MOVE_TIMEOUT)") {
		t.Fatalf("detail = %q", detail)
	}
}
