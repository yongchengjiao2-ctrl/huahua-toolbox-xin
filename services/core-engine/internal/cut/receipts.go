package cut

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Return only user-facing fields, even when a newer gateway adds admin metadata.
type cloudReceipt struct {
	Payer          string `json:"payer"`
	ReceiptID      string `json:"receiptId"`
	Time           string `json:"time"`
	Capability     string `json:"capability"`
	Product        string `json:"product"`
	BillingStatus  string `json:"billingStatus"`
	Micros         int64  `json:"micros"`
	ReservedMicros int64  `json:"reservedMicros"`
	Simulated      bool   `json:"simulated"`
	Attempted      bool   `json:"attempted"`
	Success        bool   `json:"success"`
	SkillName      string `json:"skillName,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
	ProjectID      string `json:"projectId,omitempty"`
}
type receiptList struct {
	Items []cloudReceipt `json:"items"`
}

func (h *AIHub) CloudReceipts(ctx context.Context) (receiptList, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var data receiptList
	if err := h.cloudJSON(ctx, http.MethodGet, gwPrefix+"/v1/receipts", nil, &data, nil); err != nil {
		return receiptList{}, err
	}
	if data.Items == nil {
		return receiptList{}, errors.New("云端未返回有效积分明细，请稍后重试")
	}
	return data, nil
}
