// Package admincontract defines the allow-listed fields shared by admin event projections.
package admincontract

import (
	"encoding/json"
	"net/url"
	"sort"
	"strconv"

	"time"
)

// ID is opaque. Empty historical references are null, never a display label.
type ID string

func (id ID) MarshalJSON() ([]byte, error) {
	if id == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(id))
}

type Links struct {
	UserID    ID `json:"userId"`
	AppID     ID `json:"appId"`
	FeatureID ID `json:"featureId"`
	ChannelID ID `json:"channelId"`
	ModelID   ID `json:"modelId"`
	SkillID   ID `json:"skillId"`
	TaskID    ID `json:"taskId"`
	CallID    ID `json:"callId"`
	OrderID   ID `json:"orderId"`
	LedgerID  ID `json:"ledgerId"`
	ReleaseID ID `json:"releaseId"`
}

type Event struct {
	EventID    ID         `json:"eventId"`
	Kind       string     `json:"kind"`
	OccurredAt *time.Time `json:"occurredAt"`
	Status     string     `json:"status"`
	Links      Links      `json:"links"`
}

// New projects a stored record, never inventing a timestamp or exposing a raw error.
func New(kind, id string, at time.Time, state string, links Links) Event {
	e := Event{Kind: kind, Status: "unknown", Links: links}
	if id != "" {
		e.EventID = ID(kind + ":" + id)
	}
	if !at.IsZero() {
		utc := at.UTC()
		e.OccurredAt = &utc
	}
	switch state {
	case "pending":
		e.Status = "pending"
	case "generating", "running":
		e.Status = "running"
	case "credited", "succeeded":
		e.Status = "succeeded"
	case "failed", "create_failed":
		e.Status = "failed"
	case "closed", "cancelled":
		e.Status = "cancelled"
	case "active", "revoked":
		e.Status = state
	}
	return e
}

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Pagination struct {
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

func ParsePagination(q url.Values) (Pagination, bool) {
	p := Pagination{1, 20}
	for key, dst := range map[string]*int{"page": &p.Page, "pageSize": &p.PageSize} {
		if vals, ok := q[key]; ok {
			if len(vals) != 1 {
				return Pagination{}, false
			}
			n, err := strconv.Atoi(vals[0])
			if err != nil || n < 1 {
				return Pagination{}, false
			}
			*dst = n
		}
	}
	return p, p.PageSize <= 100
}

type Page struct {
	Pagination
	Total        int     `json:"total"`
	MissingLabel string  `json:"missingLabel"`
	Items        []Event `json:"items"`
}

func (p Pagination) Events(events []Event) Page {
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.OccurredAt == nil && b.OccurredAt != nil {
			return false
		}
		if a.OccurredAt != nil && b.OccurredAt == nil {
			return true
		}
		if a.OccurredAt != nil && !a.OccurredAt.Equal(*b.OccurredAt) {
			return a.OccurredAt.After(*b.OccurredAt)
		}
		return a.EventID < b.EventID
	})
	out := Page{p, len(events), "未记录", []Event{}}
	if p.PageSize > 0 && p.Page > 0 && p.Page-1 <= len(events)/p.PageSize {
		start := (p.Page - 1) * p.PageSize
		if start < len(events) {
			out.Items = events[start:min(start+p.PageSize, len(events))]
		}
	}
	return out
}
