package catalog

import "testing"

func TestHH14RetiredRoughEntries(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	services := []string{"rc.quickcut", "rc.polish", "rc.check"}
	for _, service := range services {
		_, err = r.db.Exec(`INSERT INTO feature_drafts(app_id,feature_id,revision,name,sort_order,hidden)
			VALUES('cut',?,1,'旧本地剪法',10,0)`, "cut."+service)
		if err != nil {
			r.Close()
			t.Fatal(err)
		}
	}
	r.Close()
	r, err = OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, service := range services {
		id := "cut." + service
		if CutServiceFeatureID("roughcut", "", service) != id || CutFeatureID("roughcut", service) != "" {
			t.Fatalf("invalid legacy binding for %s", service)
		}
		for _, q := range []FeatureQuery{{AppID: "cut", FeatureID: id}, {AppID: "cut", EntryID: "right." + service}} {
			drafts, err := r.Drafts(q)
			if err != nil || len(drafts) != 0 || len(Features(q, true)) != 0 || len(Features(q, false)) != 0 {
				t.Fatalf("retired entry exposed: %v %v", q, err)
			}
		}
		var name string
		if err := r.db.QueryRow(`SELECT name FROM feature_drafts WHERE app_id='cut' AND feature_id=? AND revision=1`, id).Scan(&name); err != nil || name != "旧本地剪法" {
			t.Fatalf("legacy record lost for %s: %v", service, err)
		}
	}
	if rows := Features(FeatureQuery{AppID: "cut", EntryID: "right.rough"}, true); len(rows) != 1 || rows[0].ID != "cut.copywrite" {
		t.Fatal("incorrect active rough entry", rows)
	}
}
