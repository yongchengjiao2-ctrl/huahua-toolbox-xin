package configdraft

import (
	"encoding/json"
	"errors"
	"huahua-toolbox/core-engine/internal/catalog"
	"slices"
)

func sameHashes(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func pilotDevices(reg *catalog.Registry, e catalog.ReleaseEvent, version string) ([]catalog.PilotDevice, bool) {
	if reg.PilotDevices == nil || !e.Pilot() || version == "" || e.Tester == "" {
		return []catalog.PilotDevice{}, false
	}
	list := reg.PilotDevices(e.Tester, e.Revision, version)
	return list, slices.ContainsFunc(list, func(d catalog.PilotDevice) bool { return d.Matched })
}

// CompareFeature does not archive snapshots or change the review sequence.
func (s Service) CompareFeature(out *Center, feature string) {
	var candidate []string
	active := out.Preview != nil && len(out.History) > 0 && out.History[0].FeatureID == feature
	out.PreviewStale = active
	err := func() error {
		if !slices.Contains(out.Client.Features, feature) {
			return errors.New("当前剪辑端不支持入口")
		}
		ids, err := s.Prices.Gateway.SelectedPlans(feature)
		if err != nil {
			return err
		}
		old := map[PlanKey]Document{}
		var current, next []PlanKey
		var stable, fresh []string
		for i, k := range out.Current {
			if k.FeatureID != feature {
				continue
			}
			hash := out.Live.Stable[i]
			snap, err := s.Load(hash)
			if err != nil {
				return ErrRelease
			}
			d, err := snap.Internal()
			if err != nil {
				return ErrRelease
			}
			old[k] = d
			current = append(current, k)
			stable = append(stable, hash)
		}
		if active {
			for _, hash := range out.History[0].Candidate {
				snap, err := s.Load(hash)
				if err != nil {
					return ErrRelease
				}
				d, err := snap.Internal()
				if err != nil {
					return ErrRelease
				}
				if d.Feature.ID == feature {
					candidate = append(candidate, hash)
				}
			}
		}
		drafts := map[PlanKey]Document{}
		for _, id := range ids {
			key := PlanKey{feature, id}
			raw, err := s.build(Request{AppID: "cut", FeatureID: feature, PlanID: id, Client: out.Client})
			if err != nil {
				return err
			}
			var d Document
			if json.Unmarshal(raw, &d) != nil {
				return ErrRelease
			}
			drafts[key] = d
			next = append(next, key)
			fresh = append(fresh, Snapshot{string(raw)}.Hash())
		}
		out.DraftChanged = !sameHashes(stable, fresh)
		out.PreviewStale = active && !sameHashes(candidate, fresh)
		out.DraftImpact = impacts(current, next, old, drafts)
		return nil
	}()
	if err != nil {
		out.DraftError = err.Error()
	}
}
