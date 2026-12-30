package cutgw

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// Called with the release manifest read-locked before channelMu. Never trust
// a browser's cached impact list, or confuse a draft unbind with publication.
func (g *Gateway) validateRemoval(d channelFile, channel string) error {
	managed := map[string]bool{}
	for _, r := range g.store.Routes() {
		if r.ChannelID != channel {
			continue
		}
		if !r.ManagedBinding || !r.UseChannelKey {
			return fmt.Errorf("请先解除渠道账户引用：%s", r.ID)
		}
		managed[r.ID] = true
	}
	for _, f := range d.Workflows {
		for _, s := range f.Steps {
			if managed[s.Primary.RouteID] || s.Backup != nil && managed[s.Backup.RouteID] {
				return fmt.Errorf("请先解除草稿绑定：%s / %s", f.FeatureID, f.PlanID)
			}
		}
	}
	for _, set := range []*editSkillSet{d.SkillSet, d.SkillDraft} {
		if set == nil {
			continue
		}
		for _, p := range set.Skills {
			for _, route := range p.ServiceIDs {
				if managed[route] {
					return fmt.Errorf("请先移除方案中的服务引用：%s", p.Name)
				}
			}
		}
	}
	if g.releases == nil {
		return nil
	}
	unavailable := errors.New("无法核实发布引用，暂不能删除渠道")
	live, err := g.releases.ReleaseState()
	if err != nil {
		return unavailable
	}
	hashes := live.Stable
	if live.Pilot() {
		hashes = slices.Concat(hashes, live.Candidate)
	}
	for _, hash := range hashes {
		raw, err := g.releases.Compiled(hash)
		var doc struct{ Workflow FrozenWorkflow }
		if err != nil || json.Unmarshal(raw, &doc) != nil || len(doc.Workflow.Steps) == 0 {
			return unavailable
		}
		for _, s := range doc.Workflow.Steps {
			if s.Primary.Route.ChannelID == channel || s.Backup != nil && s.Backup.Route.ChannelID == channel {
				return fmt.Errorf("正式版或灰度版仍在使用，请先换绑或发布下线：%s / %s", s.FeatureID, doc.Workflow.Plan.ID)
			}
		}
	}
	return nil
}

// Only disposable bindings created from the model picker can be collected.
// Never delete a manually managed route or carry a secret to another account.
func (g *Gateway) removeChannel(path string, d channelFile, i int) (int, any) {
	c := d.Items[i]
	delete(d.Keys, c.ID)
	delete(d.Secrets, c.ID)
	delete(d.Checks, c.ID)
	d.Deleted[c.ID] = c.Rev
	d.Items = slices.Delete(d.Items, i, i+1)
	store := g.store
	store.mu.Lock()
	defer store.mu.Unlock()
	before := store.routes
	next := slices.DeleteFunc(slices.Clone(before), func(r Route) bool { return r.ChannelID == c.ID && r.ManagedBinding && r.UseChannelKey })
	changed := len(next) != len(before)
	if changed {
		store.routes = next
		if store.saveLocked() != nil {
			store.routes = before
			return 500, "无法清理已解除的模型绑定"
		}
	}
	if saveChannels(path, d) != nil {
		if changed {
			store.routes = before
			if store.saveLocked() != nil {
				store.routes = next
				return 500, "渠道已保留，模型绑定恢复失败，请核对"
			}
		}
		return 500, "删除渠道失败"
	}
	return 200, map[string]bool{"ok": true}
}

// DeleteArchivedChannel is limited to credential cleanup on the retired
// gateway. It cannot create, reactivate, test, or route a legacy channel.
func (g *Gateway) DeleteArchivedChannel(id string, rev int64) (int, any) {
	if !g.MCPOnly() {
		return 403, "仅支持清理已经停用的剪辑渠道"
	}
	if !routeID.MatchString(id) || rev < 1 {
		return 400, "请选择要删除的渠道并刷新版本"
	}
	return g.channelSave("DELETE", Channel{ID: id, Rev: rev}, "", false, "", false)
}
