package huahua

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// HC-21：给发往花花官方网关的请求写上真实操作者。core-engine 只有在网关 Key 校验通过后才认这两个头，
// 缺少操作者的请求一律拒绝，所以这里宁可报错也不猜。

var (
	errGatewayActorMissing = errors.New("无法确认这次生成属于哪个花花账号，请求未发出，也没有扣费；请刷新画布后重试")
	errGatewayTeamMissing  = errors.New("这个团队空间没有对应的花花团队，请求未发出，也没有扣费")
)

func (b *Bridge) signGatewayActor(req *http.Request, actor service.GatewayActor) error {
	if !b.isGatewayURL(req.URL) {
		return nil
	}
	// 先清掉可能由渠道自定义头带进来的同名头。
	req.Header.Del(HeaderActingUser)
	req.Header.Del(HeaderActingTeam)
	req.Header.Del(headerMaxCharge)
	if isSignedMediaURL(req.URL) { // 签名下载地址不看身份
		return nil
	}
	subject := b.subjectOf(actor.UserID)
	if subject == "" {
		return errGatewayActorMissing
	}
	if actor.TeamID != "" {
		team := b.HuahuaTeamIDOf(actor.TeamID)
		if team == "" {
			return errGatewayTeamMissing
		}
		req.Header.Set(HeaderActingTeam, team)
	}
	req.Header.Set(HeaderActingUser, subject)
	req.Header.Set(headerPriceConfirm, "explicit") // HC-28：画布有确认按钮，网关必须等用户点
	if actor.MaxCharge != nil {
		req.Header.Set(headerMaxCharge, strconv.FormatInt(*actor.MaxCharge, 10))
	}
	return nil
}

// subjectOf 把引擎内的用户 ID 换成花花用户 ID；不是花花账号时返回空串。
func (b *Bridge) subjectOf(userID string) string {
	if strings.TrimSpace(userID) == "" {
		return ""
	}
	var link model.UserIdentity
	if err := b.db.Where("provider = ? AND user_id = ?", IdentityProvider, userID).First(&link).Error; err != nil {
		return ""
	}
	return link.Subject
}

// isGatewayURL 判断请求是否发往官方网关。引擎刚启动、还没收到第一次同步时，以库里官方渠道的地址为准。
func (b *Bridge) isGatewayURL(target *url.URL) bool {
	b.ledgerMu.RLock()
	base := b.ledgerBase
	b.ledgerMu.RUnlock()
	if base == "" {
		id, err := b.officialChannelID()
		if err != nil || id == "" {
			return false
		}
		var channel model.ModelChannel
		if err := b.db.Select("base_url").Where("id = ?", id).First(&channel).Error; err != nil {
			return false
		}
		base = channel.BaseURL
	}
	gateway, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || gateway.Host == "" || !strings.EqualFold(gateway.Host, target.Host) || gateway.Scheme != target.Scheme {
		return false
	}
	return target.Path == gateway.Path || strings.HasPrefix(target.Path, gateway.Path+"/")
}

func isSignedMediaURL(target *url.URL) bool {
	return strings.Contains(target.Path, "/media/") && target.Query().Get("sig") != ""
}
