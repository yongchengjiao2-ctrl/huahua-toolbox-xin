package catalog

import (
	"database/sql"
	"encoding/json"
	"time"
)

// Do not let a JSON null silently turn into a zero-price override.
type PriceAmounts map[string]int64

func (p *PriceAmounts) UnmarshalJSON(raw []byte) error {
	var entries map[string]*int64
	if err := json.Unmarshal(raw, &entries); err != nil {
		return err
	}
	amounts := PriceAmounts{}
	for id, value := range entries {
		if value == nil {
			return ErrInvalid
		}
		amounts[id] = *value
	}
	*p = amounts
	return nil
}

type Promotion struct {
	Price *int64    `json:"micros"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type PriceRule struct {
	AppID     string       `json:"appId"`
	FeatureID string       `json:"featureId"`
	Revision  int64        `json:"revision"`
	Unit      string       `json:"unit"`
	Base      *int64       `json:"baseMicros"`
	Services  PriceAmounts `json:"serviceMicros"`
	Schemes   PriceAmounts `json:"schemeMicros"`
	Members   PriceAmounts `json:"memberMicros"`
	Promo     *Promotion   `json:"promotion"`
}

func (r *Registry) PriceDraft(app, id string) (PriceRule, error) {
	var raw string
	err := r.db.QueryRow(`SELECT rules FROM price_drafts WHERE app_id=? AND feature_id=? ORDER BY revision DESC LIMIT 1`, app, id).Scan(&raw)
	if err == sql.ErrNoRows {
		return PriceRule{AppID: app, FeatureID: id}, nil
	}
	if err != nil {
		return PriceRule{}, err
	}
	var rule PriceRule
	err = json.Unmarshal([]byte(raw), &rule)
	return rule, err
}

func (r *Registry) AppendPriceDraft(rule PriceRule) error {
	rev := rule.Revision
	rule.Revision++
	raw, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	res, err := r.db.Exec(`INSERT INTO price_drafts(app_id,feature_id,revision,rules)
 SELECT ?,?,?,? WHERE ?=COALESCE((SELECT MAX(revision) FROM price_drafts WHERE app_id=? AND feature_id=?),0)`,
		rule.AppID, rule.FeatureID, rule.Revision, string(raw), rev, rule.AppID, rule.FeatureID)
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
