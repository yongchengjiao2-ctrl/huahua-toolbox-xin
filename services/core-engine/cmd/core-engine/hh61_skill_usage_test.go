package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"huahua-toolbox/core-engine/internal/adminaccess"
	"huahua-toolbox/core-engine/internal/catalog"
	"huahua-toolbox/core-engine/internal/membership"
)

func TestHH61SkillUsage(t *testing.T) {
	t.Setenv("HUAHUA_MASTER_KEY", "")
	t.Setenv("HUAHUA_CUT_BILLING", "0")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app, err := buildCloudApp(AppConfig{Mode: "server", DataDir: t.TempDir(), AnchorDir: t.TempDir(), WebDir: resolveCanonicalWebDir(), PublicURL: "https://test.invalid"}, false, false)
	check(err)
	defer app.Shutdown()
	srv := httptest.NewServer(app.Handler)
	defer srv.Close()
	const path = "/api/v1/cut/admin/skill-usage"
	const password = "Test#2026!"
	root, _ := bootstrapAdminHelper(t, app, srv.URL, "skill_root", password)
	user, u := seedSiteMember(t, app, "skill_one", password, "First")
	_, v := seedSiteMember(t, app, "skill_two", password, "Second")
	call := func(token, method, url, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d %.160s", method, url, w.Code, want, w.Body.String())
		}
		if url == path && want == 200 && !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal("cacheable")
		}
		return strings.TrimSpace(w.Body.String())
	}
	role := func(name string) string {
		tok, id := seedSiteMember(t, app, "skill_"+name, password, name)
		call(root, "PUT", adminaccess.Roles, fmt.Sprintf(`{"userId":%q,"role":%q,"reason":"onboarding"}`, id, name), 200)
		return tok
	}
	ai := role("ai")
	call(role("finance"), "GET", path, "", 403)
	call(user, "GET", path, "", 403)
	call("", "GET", path, "", 401)
	call(ai, "POST", path, "{}", 403)
	if got := call(root, "GET", path, "", 200); got != `{"items":[],"readOnly":false}` {
		t.Fatal(got)
	}
	now := time.Now().UTC()
	const refs = `[{"id":"story","name":"PRIVATE","version":1},{"featureId":"cut.copywrite","id":"story"},{"id":"dep"}]`
	seed := func(uid, key, outcome, supplier, skills string) {
		task, err := app.Membership.ConfirmCut(uid, key, key, key, 0, func(membership.PricingAccount, time.Time) (membership.CutTaskBinding, error) {
			return membership.CutTaskBinding{RequestDigest: key, FeatureID: "cut.copywrite", PlanID: "story", ConfigHash: "archive", PriceJSON: "{}"}, nil
		})
		check(err)
		a := catalog.Attempt{Number: 1, Step: "one", Feature: "cut.vision", Started: now, Finished: &now, Status: "success", Supplier: supplier, Skills: json.RawMessage(skills)}
		check(app.applications.SaveAttempt(task.TaskID, a))
		check(app.applications.SaveAttempt(task.TaskID, a))
		a.Number = 2
		a.Status = "failed"
		check(app.applications.SaveAttempt(task.TaskID, a))
		a.Number = 3
		a.Status = "success"
		a.Finished = nil
		check(app.applications.SaveAttempt(task.TaskID, a))
		if outcome != "" {
			for range 2 {
				_, err = app.Membership.FinalizeCut(uid, task.TaskID, outcome)
				check(err)
			}
		}
	}
	seed(u, "a", "applied", "", refs)
	seed(u, "b", "applied", "", refs)
	seed(v, "c", "applied", "", `[{"id":"story","version":2}]`)
	seed(v, "d", "applied", "", `[{"featureId":"cut.vision","id":"story"}]`)
	seed(v, "e", "failed", "", refs)
	seed(v, "f", "applied", "https://mock.invalid", refs)
	seed(v, "g", "", "", refs)
	seed(v, "h", "applied", "", "null")
	const expected = `{"items":[{"featureId":"cut.copywrite","skillId":"story","users":2,"calls":3},{"featureId":"cut.copywrite","skillId":"dep","users":1,"calls":2},{"featureId":"cut.vision","skillId":"story","users":1,"calls":1}],"readOnly":false}`
	for _, token := range []string{root, ai, ai} {
		if got := call(token, "GET", path, "", 200); got != expected {
			t.Fatal(got)
		}
	}
}
