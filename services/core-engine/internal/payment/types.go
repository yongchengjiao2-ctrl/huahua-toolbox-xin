package payment

import (
	"context"
	"net/http"
	"time"
)

const (
	ProviderWeChatNative = "wechat_native"
	ProviderAlipay       = "alipay"
	ProviderEpay         = "epay"
	ProviderXunHuPay     = "xunhupay"
	ProviderZhiFuFM      = "zhifufm"
	ProviderLocalSandbox = "local_sandbox"
)

// KeepExistingSecretToken is returned to Admin UI for masked secrets; if sent back unchanged or empty
// during an update of an existing config, the gateway retains the previous encrypted secret value.
const KeepExistingSecretToken = "__KEEP_SECRET__"

type Config map[string]string

type FieldSpec struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
	Placeholder string `json:"placeholder,omitempty"`
	Default     string `json:"default,omitempty"`
}

type NotificationHTTPResponse struct {
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
	Body        string `json:"body"`
}

type ProviderDescriptor struct {
	ID              string                   `json:"id"`
	Name            string                   `json:"name"`
	Badge           string                   `json:"badge"`
	CheckoutMode    string                   `json:"checkoutMode"` // qr_code | redirect
	Fields          []FieldSpec              `json:"fields"`
	SuccessResponse NotificationHTTPResponse `json:"-"`
	FailureResponse NotificationHTTPResponse `json:"-"`
}

type CreateOrderRequest struct {
	MerchantOrderNo string
	Description     string
	AmountFen       int64
	Currency        string
	NotifyURL       string
	ReturnURL       string
	SubPayType      string // Optional sub-channel: wxpay | alipay | qqpay | wechat
	ExpiresAt       time.Time
}

type CheckoutResult struct {
	Mode       string    `json:"mode"`                 // qr_code | redirect | sandbox
	Value      string    `json:"value"`                // code_url or redirect URL
	QRImageURL string    `json:"qrImageUrl,omitempty"` // Direct QR image URL when upstream returns an image link
	ExpiresAt  time.Time `json:"expiresAt"`
}

type QueryOrderRequest struct {
	MerchantOrderNo string
	ProviderTradeNo string
}

type OrderQueryResult struct {
	MerchantOrderNo string    `json:"merchantOrderNo"`
	ProviderTradeNo string    `json:"providerTradeNo,omitempty"`
	ProviderStatus  string    `json:"providerStatus"`
	AmountFen       int64     `json:"amountFen,omitempty"`
	Currency        string    `json:"currency,omitempty"`
	Paid            bool      `json:"paid"`
	Closed          bool      `json:"closed,omitempty"`
	PaidAt          time.Time `json:"paidAt,omitempty"`
	RawMessage      string    `json:"rawMessage,omitempty"`
}

type VerifiedNotification struct {
	EventID         string
	MerchantOrderNo string
	ProviderTradeNo string
	ProviderStatus  string
	AmountFen       int64
	Currency        string
	Paid            bool
	PaidAt          time.Time
}

type Provider interface {
	Descriptor() ProviderDescriptor
	ValidateConfig(cfg Config) error
	CreateOrder(ctx context.Context, cfg Config, req CreateOrderRequest) (CheckoutResult, error)
	VerifyNotification(ctx context.Context, cfg Config, headers http.Header, rawBody []byte) (VerifiedNotification, error)
}

type OrderQuerier interface {
	QueryOrder(ctx context.Context, cfg Config, req QueryOrderRequest) (OrderQueryResult, error)
}
