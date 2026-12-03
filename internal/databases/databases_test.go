package databases

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vertracloud/cli/internal/ui"
	"github.com/vertracloud/sdk-api-go/rest"
	"github.com/vertracloud/sdk-api-go/vertracloud"
)

type lifecycleFake struct {
	vertracloud.DatabasesService
	called string
}

func (f *lifecycleFake) Start(_ context.Context, id string, _ ...rest.RequestOpt) (vertracloud.DatabaseOperationResponse, error) {
	f.called = "start:" + id
	return vertracloud.DatabaseOperationResponse{}, nil
}

func (f *lifecycleFake) Stop(_ context.Context, id string, _ ...rest.RequestOpt) (vertracloud.DatabaseOperationResponse, error) {
	f.called = "stop:" + id
	return vertracloud.DatabaseOperationResponse{}, nil
}

func TestLifecycleReturnsNodeCompatibleShape(t *testing.T) {
	fake := &lifecycleFake{}
	client := &vertracloud.Client{Databases: fake}
	for _, action := range []string{"start", "stop"} {
		got, err := Run(context.Background(), client, action, []string{"db-1"})
		if err != nil {
			t.Fatal(err)
		}
		value, ok := got.(map[string]string)
		if !ok || value["id"] != "db-1" || value["action"] != action || fake.called != action+":db-1" {
			t.Fatalf("%s returned %v and called %q", action, got, fake.called)
		}
	}
}

func TestPresentDatabasesIncludesSavedFoldersAndFavorites(t *testing.T) {
	databases := []vertracloud.Database{{ID: "db-1", Name: "primary"}}
	organization := vertracloud.WorkspaceResourceOrganization{
		Folders:   []vertracloud.WorkspaceResourceFolder{{Name: "Data", Resources: []vertracloud.WorkspaceFolderItem{{WorkspaceResourceRef: vertracloud.WorkspaceResourceRef{ResourceType: vertracloud.WorkspaceResourceTypeDatabase, ResourceID: "db-1"}}}}},
		Favorites: []vertracloud.WorkspaceFavorite{{WorkspaceResourceRef: vertracloud.WorkspaceResourceRef{ResourceType: vertracloud.WorkspaceResourceTypeDatabase, ResourceID: "db-1"}}},
	}
	rows := presentDatabases(databases, organization)
	if len(rows) != 1 || rows[0]["folder"] != "Data" || rows[0]["favorite"] != true {
		t.Fatalf("human rows = %#v", rows)
	}
}

func TestMatchesDatabaseFilters(t *testing.T) {
	database := vertracloud.Database{
		Name:   "Production PostgreSQL",
		Type:   vertracloud.DatabaseTypePostgreSQL,
		Status: vertracloud.DatabaseStatusUp,
		RAM:    2048,
	}
	for _, test := range []struct {
		name    string
		filters []string
		want    bool
	}{
		{"name substring", []string{"name=postgres"}, true},
		{"type exact", []string{"type=POSTGRES"}, true},
		{"ram comparison", []string{"ram>=1024", "ram<4096"}, true},
		{"status mismatch", []string{"status=down"}, false},
		{"multiple predicates", []string{"name=prod", "status=up", "ram=2048"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := matches(database, test.filters)
			if err != nil {
				t.Fatalf("matches returned error: %v", err)
			}
			if got != test.want {
				t.Fatalf("matches(%v) = %v, want %v", test.filters, got, test.want)
			}
		})
	}
}

func TestSplitFilterRejectsMalformedExpressions(t *testing.T) {
	for _, expression := range []string{"", "status", "=up"} {
		if _, _, _, err := splitFilter(expression); err == nil {
			t.Fatalf("splitFilter(%q) accepted malformed expression", expression)
		}
	}
}

func TestMatchesRejectsUnsupportedFilterOperatorsAndValues(t *testing.T) {
	database := vertracloud.Database{RAM: 1024, Status: vertracloud.DatabaseStatusUp}
	for _, expression := range []string{"status>up", "ram>=not-a-number", "status!=up"} {
		if _, err := matches(database, []string{expression}); err == nil {
			t.Fatalf("matches(%q) accepted invalid filter", expression)
		}
	}
}

func TestDatabaseType(t *testing.T) {
	if got, err := dbType("MySQL"); err != nil || got != vertracloud.DatabaseTypeMySQL {
		t.Fatalf("dbType(MySQL) = %v, %v", got, err)
	}
	if _, err := dbType("sqlite"); err == nil {
		t.Fatal("dbType(sqlite) accepted unsupported type")
	}
}

func TestIntermixFlagsAcceptsOptionsAfterID(t *testing.T) {
	got := intermixFlags([]string{"db-1", "--name", "new-name", "--ram=2048"}, map[string]bool{"--name": true, "--ram": true}, nil)
	want := []string{"--name", "new-name", "--ram=2048", "db-1"}
	if len(got) != len(want) {
		t.Fatalf("intermixFlags returned %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("intermixFlags returned %v, want %v", got, want)
		}
	}
}

func TestProjectDatabaseID(t *testing.T) {
	directory := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(directory); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.WriteFile(filepath.Join(directory, "vertracloud.config"), []byte("# local project\nID= db-42\n"), 0600); err != nil {
		t.Fatal(err)
	}
	id, err := projectDatabaseID()
	if err != nil || id != "db-42" {
		t.Fatalf("projectDatabaseID() = %q, %v", id, err)
	}
}

func TestDestructiveCommandsRequireYes(t *testing.T) {
	client := &vertracloud.Client{}
	if _, err := Run(context.Background(), client, "delete", []string{"db-1"}); err == nil {
		t.Fatal("delete without --yes was accepted")
	}
	if _, err := Run(context.Background(), client, "reset", []string{"db-1"}); err == nil {
		t.Fatal("reset without --yes was accepted")
	}
	if _, err := Run(context.Background(), client, "credentials", []string{"reset", "password", "db-1"}); err == nil {
		t.Fatal("credential reset without --yes was accepted")
	}
}

type versionsFake struct {
	vertracloud.DatabasesService
	catalog vertracloud.DatabaseVersions
	created *vertracloud.DatabaseCreateBody
}

func (f *versionsFake) Versions(_ context.Context, _ ...rest.RequestOpt) (vertracloud.DatabaseVersions, error) {
	return f.catalog, nil
}

func (f *versionsFake) Create(_ context.Context, params vertracloud.DatabaseCreateBody, _ ...rest.RequestOpt) (vertracloud.Database, error) {
	f.created = &params
	return vertracloud.Database{ID: "db-1", Version: params.Version}, nil
}

func TestVersionsOrdersByTypeAndKeepsCatalog(t *testing.T) {
	fake := &versionsFake{catalog: vertracloud.DatabaseVersions{
		"3": {Recommended: "8.2", Available: []string{"8.2", "7.2"}},
		"1": {Recommended: "18", Available: []string{"18", "17"}},
	}}
	got, err := Run(context.Background(), &vertracloud.Client{Databases: fake}, "versions", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := got.(ui.Presentation).Human.([]map[string]any)
	if len(rows) != 2 || rows[0]["type"] != float64(1) || rows[0]["available"] != "18, 17" || rows[1]["recommended"] != "8.2" {
		t.Fatalf("rows = %#v", rows)
	}
}

func TestCreateSendsVersionOnlyWhenGiven(t *testing.T) {
	for _, test := range []struct {
		name    string
		args    []string
		version string
		sent    bool
	}{
		{"explicit version", []string{"--version", " 17 "}, "17", true},
		{"no version", nil, "", false},
		{"snapshot keeps its line", []string{"--snapshot", "snap-1"}, "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := &versionsFake{}
			args := append([]string{"--name", "a", "--memory", "512", "--type", "postgres"}, test.args...)
			if _, err := Run(context.Background(), &vertracloud.Client{Databases: fake}, "create", args); err != nil {
				t.Fatal(err)
			}
			if fake.created == nil || fake.created.Version != test.version {
				t.Fatalf("created = %#v, want version %q", fake.created, test.version)
			}
			payload, err := json.Marshal(fake.created)
			if err != nil {
				t.Fatal(err)
			}
			if has := strings.Contains(string(payload), `"version"`); has != test.sent {
				t.Fatalf("body = %s, version sent = %v", payload, has)
			}
		})
	}
}

func TestPresentVersionsKeepsUnknownKeys(t *testing.T) {
	rows := presentVersions(vertracloud.DatabaseVersions{"x": {Recommended: "1"}})
	if rows[0]["type"] != "x" {
		t.Fatalf("rows = %#v", rows)
	}
}

type destructiveFake struct {
	vertracloud.DatabasesService
	deleted, reset string
}

func (f *destructiveFake) Delete(_ context.Context, id string, _ ...rest.RequestOpt) (string, error) {
	f.deleted = id
	return id, nil
}

func (f *destructiveFake) Reset(_ context.Context, id string, _ ...rest.RequestOpt) (vertracloud.DatabaseOperationResponse, error) {
	f.reset = id
	return vertracloud.DatabaseOperationResponse{Status: "success"}, nil
}

func TestDeleteAndResetWithYesRunRightAwayAndReturnTheID(t *testing.T) {
	fake := &destructiveFake{}
	client := &vertracloud.Client{Databases: fake}
	for _, command := range []string{"delete", "reset"} {
		got, err := Run(context.Background(), client, command, []string{"db-1", "--yes"})
		want := map[string]string{"id": "db-1"}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %#v, err %v", command, got, err)
		}
	}
	if fake.deleted != "db-1" || fake.reset != "db-1" {
		t.Errorf("deleted=%q reset=%q", fake.deleted, fake.reset)
	}
}

type certService struct {
	vertracloud.DatabasesCredentialsCertificateService
	fake *certFake
}

func (s certService) Reset(context.Context, string, ...rest.RequestOpt) (vertracloud.DatabaseCertificateReset, error) {
	s.fake.resets++
	return s.fake.cert, s.fake.resetErr
}

type certCredentials struct {
	vertracloud.DatabasesCredentialsService
	fake *certFake
}

func (c certCredentials) Certificate() vertracloud.DatabasesCredentialsCertificateService {
	return certService{fake: c.fake}
}

type certFake struct {
	vertracloud.DatabasesService
	db       vertracloud.Database
	cert     vertracloud.DatabaseCertificateReset
	resetErr error
	getErr   error
	resets   int
}

func (f *certFake) Get(context.Context, string, ...rest.RequestOpt) (vertracloud.Database, error) {
	return f.db, f.getErr
}

func (f *certFake) Credentials() vertracloud.DatabasesCredentialsService {
	return certCredentials{fake: f}
}

func captureStderr(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	return func() string {
		_ = w.Close()
		os.Stderr = old
		b, _ := io.ReadAll(r)
		return string(b)
	}
}

func runCertificateReset(t *testing.T, fake *certFake, args ...string) (any, error, string) {
	t.Helper()
	read := captureStderr(t)
	got, err := Run(context.Background(), &vertracloud.Client{Databases: fake}, "credentials", append([]string{"reset", "certificate", "db-1"}, args...))
	return got, err, read()
}

func requireDashboardOnly(t *testing.T, err error, fake *certFake) {
	t.Helper()
	apiErr, ok := rest.AsAPIError(err)
	if !ok || apiErr.Code != "WEBSITE_ONLY" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(apiErr.Message, "https://vertracloud.app/dashboard/databases/db-1") {
		t.Fatalf("message = %q", apiErr.Message)
	}
	if fake.resets != 0 {
		t.Fatalf("resets = %d", fake.resets)
	}
}

func TestCertificateResetOfALegacyHostDatabaseDoesNotCallTheAPIAndPointsToTheDashboard(t *testing.T) {
	old := ui.Locale
	t.Cleanup(func() { ui.Locale = old })
	ui.Locale = "en"
	for _, args := range [][]string{{"--yes"}, {}} {
		fake := &certFake{db: vertracloud.Database{ID: "db-1", LegacyHost: true}}
		got, err, stderr := runCertificateReset(t, fake, args...)
		if got != nil || stderr != "" {
			t.Fatalf("got %#v stderr %q", got, stderr)
		}
		requireDashboardOnly(t, err, fake)
	}
}

func TestCertificateResetTurnsAWebsiteOnlyRejectionIntoTheDashboardMessage(t *testing.T) {
	fake := &certFake{db: vertracloud.Database{ID: "db-1"}, resetErr: &rest.APIError{Code: "WEBSITE_ONLY", Message: "server text"}}
	old := ui.Locale
	t.Cleanup(func() { ui.Locale = old })
	ui.Locale = "en"
	_, err, _ := runCertificateReset(t, fake, "--yes")
	if fake.resets != 1 {
		t.Fatalf("resets = %d", fake.resets)
	}
	apiErr, ok := rest.AsAPIError(err)
	if !ok || apiErr.Code != "WEBSITE_ONLY" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(apiErr.Message, "https://vertracloud.app/dashboard/databases/db-1") || strings.Contains(err.Error(), "server text") {
		t.Fatalf("err = %v", err)
	}
}

func TestCertificateResetWithAKeyWithoutDatabasesReadStillCallsReset(t *testing.T) {
	fake := &certFake{
		getErr: &rest.APIError{Status: 403, Code: "INSUFFICIENT_SCOPE"},
		cert:   vertracloud.DatabaseCertificateReset{Host: "vertra-cloud-db1.db.ny1.example"},
	}
	got, err, _ := runCertificateReset(t, fake, "--yes")
	if err != nil || fake.resets != 1 || got.(vertracloud.DatabaseCertificateReset).Host != "vertra-cloud-db1.db.ny1.example" {
		t.Fatalf("got %#v err %v resets %d", got, err, fake.resets)
	}
}

func TestCertificateResetStillFailsWhenTheLookupFailsForOtherReasons(t *testing.T) {
	boom := errors.New("boom")
	fake := &certFake{getErr: boom}
	if _, err, _ := runCertificateReset(t, fake, "--yes"); !errors.Is(err, boom) || fake.resets != 0 {
		t.Fatalf("err = %v resets %d", err, fake.resets)
	}
}

func TestCertificateResetKeepsOtherErrors(t *testing.T) {
	boom := errors.New("boom")
	fake := &certFake{db: vertracloud.Database{ID: "db-1"}, resetErr: boom}
	if _, err, _ := runCertificateReset(t, fake, "--yes"); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestCertificateResetOfACurrentDatabaseResetsAndSaysNothingExtra(t *testing.T) {
	fake := &certFake{db: vertracloud.Database{ID: "db-1"}, cert: vertracloud.DatabaseCertificateReset{Host: "vertra-cloud-db1.db.ny1.example"}}
	got, err, stderr := runCertificateReset(t, fake, "--yes")
	if err != nil || fake.resets != 1 || got.(vertracloud.DatabaseCertificateReset).Host != "vertra-cloud-db1.db.ny1.example" {
		t.Fatalf("got %#v err %v resets %d", got, err, fake.resets)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestCertificateResetOfACurrentDatabaseWithoutYesAsksForYes(t *testing.T) {
	fake := &certFake{db: vertracloud.Database{ID: "db-1"}}
	_, err, stderr := runCertificateReset(t, fake)
	if err == nil || !strings.Contains(err.Error(), "requires --yes") || fake.resets != 0 || stderr != "" {
		t.Fatalf("err=%v resets=%d stderr=%q", err, fake.resets, stderr)
	}
}

func TestDashboardOnlyErrorIsLocalizedAndLinksTheDatabase(t *testing.T) {
	old := ui.Locale
	t.Cleanup(func() { ui.Locale = old })
	for locale, want := range map[string]string{"en": "only from the dashboard", "pt": "só no painel", "es": "solo en el panel"} {
		ui.Locale = locale
		apiErr, ok := rest.AsAPIError(dashboardOnlyError("db-1"))
		if !ok || !strings.Contains(apiErr.Message, want) || !strings.HasSuffix(apiErr.Message, "https://vertracloud.app/dashboard/databases/db-1") {
			t.Fatalf("%s: %+v", locale, apiErr)
		}
	}
}

func TestPasswordResetDoesNotLookTheDatabaseUp(t *testing.T) {
	fake := &certFake{db: vertracloud.Database{ID: "db-1", LegacyHost: true}}
	read := captureStderr(t)
	_, err := Run(context.Background(), &vertracloud.Client{Databases: fake}, "credentials", []string{"reset", "password", "db-1"})
	stderr := read()
	if err == nil || !strings.Contains(err.Error(), "requires --yes") || stderr != "" {
		t.Fatalf("err=%v stderr=%q", err, stderr)
	}
}

type movesFake struct {
	vertracloud.DatabasesService
	svc *dbMovesSvc
}

type dbMovesSvc struct{ listID, getID, getMove string }

func (s *dbMovesSvc) List(_ context.Context, id string, _ *vertracloud.ResourceMovesParams, _ ...rest.RequestOpt) ([]vertracloud.ResourceMove, error) {
	s.listID = id
	return nil, nil
}

func (s *dbMovesSvc) Get(_ context.Context, id, moveID string, _ ...rest.RequestOpt) (vertracloud.ResourceMove, error) {
	s.getID, s.getMove = id, moveID
	return vertracloud.ResourceMove{ID: moveID, Status: vertracloud.ResourceMoveStatusReady}, nil
}

func (f *movesFake) Moves() vertracloud.ResourceMovesService { return f.svc }

func TestMovesListAndShow(t *testing.T) {
	t.Setenv("CI", "1")
	fake := &movesFake{svc: &dbMovesSvc{}}
	client := &vertracloud.Client{Databases: fake}
	got, err := Run(context.Background(), client, "moves", []string{"db-1", "--limit", "2"})
	if err != nil || fake.svc.listID != "db-1" {
		t.Fatalf("list: %v %+v", err, fake.svc)
	}
	if p, ok := got.(ui.Presentation); !ok || p.Human == nil {
		t.Fatalf("got = %#v", got)
	}
	if _, err := Run(context.Background(), client, "moves", []string{"show", "db-1", "mv-1"}); err != nil || fake.svc.getID != "db-1" || fake.svc.getMove != "mv-1" {
		t.Fatalf("show: %v %+v", err, fake.svc)
	}
	if _, err := Run(context.Background(), client, "moves", []string{"--limit", "99", "db-1"}); err == nil {
		t.Fatal("limit above 20 must fail")
	}
}
