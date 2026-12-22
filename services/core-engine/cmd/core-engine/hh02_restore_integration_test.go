package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"

	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/assethub"
	"huahua-toolbox/core-engine/internal/siteadmin"
)

func TestHH02ColdRestore(t *testing.T) {
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	t.Setenv("HUAHUA_MASTER_KEY", "")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	start := func(root string, check func(*AppComponents)) {
		t.Helper()
		app, err := BuildApp(AppConfig{Mode: "server", DataDir: filepath.Join(root, "data"), AnchorDir: filepath.Join(root, "anchor"), PublicURL: "https://test.invalid"})
		must(err)
		defer app.Shutdown()
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/health", nil))
		if w.Code != 200 {
			t.Fatalf("health: %d", w.Code)
		}
		check(app)
	}
	read := func(path string) []byte { t.Helper(); b, err := os.ReadFile(path); must(err); return b }
	manifest := func(root string) map[string][32]byte {
		files := map[string][32]byte{}
		must(filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				t.Fatalf("unexpected special file: %s", d.Name())
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files[rel] = sha256.Sum256(read(path))
			return nil
		}))
		return files
	}
	const username = "hh02_sample"
	const password = "Sample#2026!"
	seed := t.TempDir()
	var verify func(*AppComponents)
	start(seed, func(app *AppComponents) {
		if _, ok := app.Auth.FindUser(username); ok {
			t.Fatal("sample already exists")
		}
		_, id := seedSiteMember(t, app, username, password, "HH02")
		_, err := app.Membership.AdminGiftMonth(id, "fixture", "test", time.Now())
		must(err)
		_, err = app.Membership.AdminGrantUserCredits(id, 137, 23, "fixture", "test")
		must(err)
		order, err := app.Membership.CreateRechargeOrder(id, "pack_30", "local_sandbox")
		must(err)
		state, _, ledger, _ := app.Membership.GetState(id)
		if state.PaidTierExpiresAt == nil || state.TotalAvailableMicros() == 0 || len(ledger) == 0 {
			t.Fatal("missing membership fixture")
		}
		profile := app.Webmaster.GetContactProfile()
		profile.BrandTitle = "HH02 sample"
		_, err = app.Webmaster.UpdateContactProfile("test", profile)
		must(err)
		dl, err := app.SiteAdmin.RecordDownload(siteadmin.DownloadLog{UserID: id, Version: "6.9.12", FileName: "sample.exe", ReleaseID: "legacy", IP: "192.0.2.1"})
		must(err)
		actor := assethub.Actor{UserID: id, Username: username, LoggedIn: true}
		body := makeTinyTestPNG(t)
		asset, err := app.AssetHub.CreateAssetFromUploads(actor, assethub.CreateAssetInput{Name: "HH02", Kind: assethub.KindImage, Visibility: assethub.VisibilityLocal}, []assethub.UploadedMediaFile{{Filename: "sample.png", MIMEType: "image/png", Data: body}})
		must(err)
		verify = func(a *AppComponents) {
			u, _, err := a.Auth.Login(username, password)
			must(err)
			if u.ID != id || u.DisplayName != "HH02" {
				t.Fatal("user changed")
			}
			s, _, entries, orders := a.Membership.GetState(id)
			if s.PaidTier != state.PaidTier || s.PaidTierExpiresAt == nil || !s.PaidTierExpiresAt.Equal(*state.PaidTierExpiresAt) {
				t.Fatal("membership changed")
			}
			if s.TopupAvailableMicros != state.TopupAvailableMicros || s.SubAvailableMicros != state.SubAvailableMicros || s.ReservedMicros != state.ReservedMicros || s.GiftBalanceFen != state.GiftBalanceFen || len(entries) != len(ledger) {
				t.Fatal("balance or ledger changed")
			}
			t.Logf("asset deltas: topup=%d subscription=%d reserved=%d giftFen=%d entries=%d", s.TopupAvailableMicros-state.TopupAvailableMicros, s.SubAvailableMicros-state.SubAvailableMicros, s.ReservedMicros-state.ReservedMicros, s.GiftBalanceFen-state.GiftBalanceFen, len(entries)-len(ledger))
			for i, entry := range entries {
				want := ledger[i]
				if entry.ID != want.ID || entry.UserID != id || entry.DeltaMicros != want.DeltaMicros || entry.DeltaBonusFen != want.DeltaBonusFen {
					t.Fatal("ledger entry changed")
				}
			}
			if len(orders) != 1 || orders[0].ID != order.ID || orders[0].UserID != id || orders[0].MerchantOrderNo != order.MerchantOrderNo || orders[0].AmountFen != order.AmountFen || orders[0].Status != order.Status {
				t.Fatal("order changed")
			}
			if a.Webmaster.GetContactProfile().BrandTitle != profile.BrandTitle {
				t.Fatal("config changed")
			}
			logs := a.SiteAdmin.ListDownloadLogs(siteadmin.DownloadLogFilter{})
			if logs.Total != 1 || logs.Items[0].ID != dl.ID || logs.Items[0].UserID != id || logs.Items[0].Version != dl.Version || logs.Items[0].ReleaseID != dl.ReleaseID {
				t.Fatal("download changed")
			}
			path, _, item, err := a.AssetHub.ResolveMediaFile(actor, asset.ID, asset.Files[0].ID)
			must(err)
			if item.Visibility != asset.Visibility || !bytes.Equal(read(path), body) {
				t.Fatal("asset changed")
			}
		}
	})
	t.Log("empty server healthy, synthetic records persisted")
	// Same v6 stores as 0b7654c7. Exercise the earlier site schema as well.
	site := func(root string) string { return filepath.Join(root, "data", "site_admin_state.json") }
	var legacy map[string]json.RawMessage
	must(json.Unmarshal(read(site(seed)), &legacy))
	legacy["schemaVersion"] = json.RawMessage("1")
	delete(legacy, "orderPayoutRoutings")
	raw, err := json.Marshal(legacy)
	must(err)
	must(os.WriteFile(site(seed), raw, 0600))
	expected := manifest(seed)
	copyCold := func(src string) string {
		t.Helper()
		dst := t.TempDir()
		must(os.CopyFS(dst, os.DirFS(src)))
		if !reflect.DeepEqual(manifest(dst), expected) {
			t.Fatal("snapshot mismatch")
		}
		return dst
	}
	backup := copyCold(seed)
	checkUpgrade := func(root string) {
		start(root, verify)
		var meta struct{ SchemaVersion int }
		must(json.Unmarshal(read(site(root)), &meta))
		if meta.SchemaVersion != 2 {
			t.Fatalf("site schema %d", meta.SchemaVersion)
		}
	}
	checkUpgrade(seed)
	t.Log("legacy site v1 upgraded to v2, six domains verified")
	upgraded := manifest(seed)
	must(os.WriteFile(site(seed), []byte("{"), 0600))
	if reflect.DeepEqual(manifest(seed), upgraded) {
		t.Fatal("damage not detected")
	}
	restored := copyCold(backup)
	checkUpgrade(restored)
	start(restored, verify)
	if !reflect.DeepEqual(manifest(backup), expected) {
		t.Fatal("backup modified")
	}
	t.Log("restored into fresh root, restart verified, backup unchanged")
}
