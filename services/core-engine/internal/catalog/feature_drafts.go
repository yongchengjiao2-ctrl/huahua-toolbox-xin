package catalog

import (
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FeatureDraft is an admin-only overlay. Client catalogs never consult drafts.
type FeatureDraft struct {
	Feature
	Sort     int   `json:"sort"`
	Hidden   bool  `json:"hidden"`
	Revision int64 `json:"revision"`
}

type FeatureEdit struct {
	AppID     string `json:"appId"`
	FeatureID string `json:"featureId"`
	Name      string `json:"name"`
	Sort      *int   `json:"sort"`
	Hidden    *bool  `json:"hidden"`
	Revision  *int64 `json:"revision"`
}

var ErrFeatureEdit = errors.New("功能不存在或草稿字段无效")

func (r *Registry) Drafts(q FeatureQuery) ([]FeatureDraft, error) {
	rows, err := r.db.Query(`SELECT d.feature_id,d.revision,d.name,d.sort_order,d.hidden FROM feature_drafts d
 WHERE d.app_id=? AND d.revision=(SELECT MAX(revision) FROM feature_drafts WHERE app_id=d.app_id AND feature_id=d.feature_id)`, q.AppID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	latest := map[string]FeatureDraft{}
	for rows.Next() {
		var d FeatureDraft
		if err = rows.Scan(&d.ID, &d.Revision, &d.Name, &d.Sort, &d.Hidden); err != nil {
			return nil, err
		}
		latest[d.ID] = d
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	order := map[string]int{}
	for i, f := range features {
		order[f.ID] = (i + 1) * 10
	}
	drafts := []FeatureDraft{}
	for _, f := range Features(q, false) {
		d, ok := latest[f.ID]
		if ok {
			f.Name = d.Name
		} else {
			d.Sort = order[f.ID]
		}
		d.Feature = f
		drafts = append(drafts, d)
	}
	sort.SliceStable(drafts, func(i, j int) bool { return drafts[i].Sort < drafts[j].Sort })
	return drafts, nil
}

func (r *Registry) SaveDraft(in FeatureEdit) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.FeatureID == "" || len(Features(FeatureQuery{AppID: in.AppID, FeatureID: in.FeatureID}, false)) != 1 ||
		in.Name == "" || utf8.RuneCountInString(in.Name) > 80 || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 ||
		in.Sort == nil || *in.Sort < 0 || *in.Sort > 999999 || in.Hidden == nil || in.Revision == nil || *in.Revision < 0 {
		return ErrFeatureEdit
	}
	// Compare and append in one statement so concurrent saves cannot overwrite each other.
	res, err := r.db.Exec(`INSERT INTO feature_drafts(app_id,feature_id,revision,name,sort_order,hidden)
 SELECT ?,?,?,?,?,? WHERE ?=COALESCE((SELECT MAX(revision) FROM feature_drafts WHERE app_id=? AND feature_id=?),0)`,
		in.AppID, in.FeatureID, *in.Revision+1, in.Name, *in.Sort, *in.Hidden, *in.Revision, in.AppID, in.FeatureID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}
