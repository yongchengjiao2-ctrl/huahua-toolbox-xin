package cutgw

import (
	"errors"
	"path/filepath"
	"strings"
)

// Supplier identity includes the API prefix. Several accounts can use the same
// endpoint. Account IDs are namespaced so a legacy route never aliases a channel.
type Account struct {
	SupplierID        string `json:"supplierId"`
	AccountID         string `json:"accountId"`
	CredentialVersion int64  `json:"credentialVersion"`
}

func accountFor(id, address string, version int64, sealed string) Account {
	if version == 0 && sealed != "" {
		version = 1
	}
	return Account{SupplierID: address, AccountID: id, CredentialVersion: version}
}

// Atomic channel file replacement gives readers a consistent snapshot. Do not
// acquire channelMu here: the Skill editor can already hold it when listing routes.
func (s *Store) accountData() channelFile {
	d, err := readChannels(filepath.Join(filepath.Dir(s.path), "channels.json"))
	if err != nil {
		return channelFile{}
	}
	return d
}

func (d channelFile) shared(r Route) (Channel, bool) {
	for _, c := range d.Items {
		if c.ID == r.ChannelID && c.BaseURL == r.BaseURL {
			return c, !c.Disabled && strings.HasPrefix(d.Keys[c.ID], "enc:")
		}
	}
	return Channel{}, false
}

func (s *Store) routeKey(r *Route) (string, error) {
	if !r.UseChannelKey {
		return s.open(r.APIKey)
	}
	d := s.accountData()
	c, ok := d.shared(*r)
	r.Account = c.Account
	if ok {
		if key, err := s.open(d.Keys[c.ID]); err == nil && key != "" {
			return key, nil
		}
	}
	return "", errors.New("渠道账户已停用、地址不匹配或密钥不可用")
}

func (s *Store) channelReferences() map[string][]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	refs := map[string][]string{}
	for _, r := range s.routes {
		if r.UseChannelKey {
			refs[r.ChannelID] = append(refs[r.ChannelID], r.ID+" · "+defaultStr(r.Capability, defaultCap(r.Kind)))
		}
	}
	return refs
}
