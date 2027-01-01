package editing

import (
	"errors"
	"fmt"
	"strings"

	"huahua-toolbox/core-engine/internal/membership"
)

var (
	// ErrBYOKUnverified：免扣积分由网页上的一个开关决定，改请求就能白用。
	// 直接改成照价扣又会让开着开关的人被意外扣费，所以先拒绝并说明怎么办。
	ErrBYOKUnverified = errors.New("「BYOK 零扣分模式」只用于自己的接口：请填写接口地址和密钥、选择云端接口后再执行，或关闭它按站长定的价格扣积分。本次没有扣积分")
	// ErrDuplicateRequest：同一编号已经做过或正在做，重做会白用一次。
	ErrDuplicateRequest = errors.New("这次请求已经提交过，没有重复扣积分，请刷新查看结果")
)

// checkCodexBYOK 只认真的用自己接口的调用：选了云端接口（失败直接报错，不会改用内置引擎）、
// 填了自己的地址和密钥，并且不是内置预设。站长关掉收费时本来就不扣，不用拦。
func (s *Service) checkCodexBYOK(req *CodexExecuteRequest) error {
	if !req.UseBYOK || s.membership == nil {
		return nil
	}
	own := strings.EqualFold(strings.TrimSpace(req.DriverMode), CodexDriverLLMAPI) && strings.TrimSpace(req.Preset) == "" &&
		strings.TrimSpace(req.APIKey) != "" && strings.TrimSpace(req.BaseURL) != ""
	if own {
		return nil
	}
	if s.membership.FirstMonthFreeNoPoints() {
		req.UseBYOK = false
		return nil
	}
	return ErrBYOKUnverified
}

// CheckCodexRequest、CheckRoughCutRequest 在 HTTP 入口调用，处理网页传来的免扣标记。
func (s *Service) CheckCodexRequest(req *CodexExecuteRequest) error { return s.checkCodexBYOK(req) }

// 粗剪在本机识别，没有「用自己接口」这回事，网页传来的免扣标记一律不认。
func (s *Service) CheckRoughCutRequest(req *RoughCutRequest) { req.UseBYOK = false }

// reserveOnce 冻结积分并占住请求编号，done 在任务结束时调用。
// 同一编号正在处理或已经扣过的，直接拒绝；上次失败退回过的，换序号重新冻结。
func (s *Service) reserveOnce(userID, scene, key, prefix string, byok bool) (res *membership.BillingReservation, done func(), err error) {
	key = strings.TrimSpace(key)
	if key == "" {
		res, err = s.membership.ReserveForApp("cut", userID, "", scene, prefix+newHexID(8), 0, byok)
		return res, func() {}, err
	}
	slot := userID + "\x00" + scene + "\x00" + key
	if _, busy := s.billingBusy.LoadOrStore(slot, true); busy {
		return nil, nil, ErrDuplicateRequest
	}
	done = func() { s.billingBusy.Delete(slot) }
	// 编号带上项目名，免得拿同一个编号在两项功能里只扣一次。
	for try, id := 1, scene+":"+key; ; try++ {
		if try > 1 {
			id = fmt.Sprintf("%s:%s#%d", scene, key, try)
		}
		res, err = s.membership.ReserveForApp("cut", userID, "", scene, id, 0, byok)
		if err == nil && res.Status == membership.ReservationRefunded {
			continue
		}
		if err == nil && res.Status != membership.ReservationActive {
			err = ErrDuplicateRequest
		}
		if err != nil {
			done()
			return nil, nil, err
		}
		return res, done, nil
	}
}
