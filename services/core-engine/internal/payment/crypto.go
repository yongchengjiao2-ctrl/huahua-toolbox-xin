package payment

import (
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// LoadOrCreateMasterKey loads a 32-byte AES-256 master key from HUAHUA_MASTER_KEY
// or persists a newly generated cryptographically random key in <dataDir>/.master-key.
func LoadOrCreateMasterKey(dataDir string) ([]byte, error) {
	if envVal := strings.TrimSpace(os.Getenv("HUAHUA_MASTER_KEY")); envVal != "" {
		return normalizeMasterKeyBytes(envVal), nil
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	keyFile := filepath.Join(dataDir, ".master-key")
	if raw, err := os.ReadFile(keyFile); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if decoded, decErr := hex.DecodeString(trimmed); decErr == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("生成主密钥失败: %w", err)
	}
	tmp := keyFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, fmt.Errorf("写入主密钥文件失败: %w", err)
	}
	if err := os.Rename(tmp, keyFile); err != nil {
		return nil, fmt.Errorf("持久化主密钥文件失败: %w", err)
	}
	return key, nil
}

func normalizeMasterKeyBytes(raw string) []byte {
	if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) == 32 {
		return decoded
	}
	if len([]byte(raw)) == 32 {
		return []byte(raw)
	}
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// EncryptAESGCM encrypts plaintext with AES-256-GCM using a 12-byte random nonce and optional AAD.
func EncryptAESGCM(masterKey, plaintext, aad []byte) (string, error) {
	if len(masterKey) != 32 {
		return "", errors.New("AES-256-GCM 主密钥必须为 32 字节")
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, aad)
	return "v1:" + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptAESGCM decrypts an AES-256-GCM ciphertext produced by EncryptAESGCM.
func DecryptAESGCM(masterKey []byte, encoded string, aad []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("AES-256-GCM 主密钥必须为 32 字节")
	}
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, "v1:") {
		return nil, errors.New("不支持的密文版本头")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(trimmed, "v1:"))
	if err != nil {
		return nil, fmt.Errorf("密文 Base64 解码失败: %w", err)
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns+gcm.Overhead() {
		return nil, errors.New("密文长度损坏")
	}
	plaintext, err := gcm.Open(nil, raw[:ns], raw[ns:], aad)
	if err != nil {
		return nil, errors.New("AES-256-GCM 认证解密失败（密文被篡改或主密钥不匹配）")
	}
	return plaintext, nil
}

// EncryptConfigMap canonicalizes, hashes, and AES-256-GCM encrypts a payment provider config bound to providerID.
func EncryptConfigMap(masterKey []byte, providerID string, cfg Config) (cipherText string, digestHex string, err error) {
	keys := make([]string, 0, len(cfg))
	clean := make(map[string]string, len(cfg))
	for k, v := range cfg {
		clean[k] = strings.TrimSpace(v)
		keys = append(keys, k)
	}
	sort.Strings(keys)
	canonicalBytes, err := json.Marshal(clean)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(canonicalBytes)
	cipherStr, err := EncryptAESGCM(masterKey, canonicalBytes, []byte("provider:"+providerID))
	if err != nil {
		return "", "", err
	}
	return cipherStr, hex.EncodeToString(sum[:]), nil
}

// DecryptConfigMap decrypts a provider's encrypted configuration back into memory.
func DecryptConfigMap(masterKey []byte, providerID, cipherText string) (Config, error) {
	plain, err := DecryptAESGCM(masterKey, cipherText, []byte("provider:"+providerID))
	if err != nil {
		return nil, err
	}
	var out Config
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, fmt.Errorf("解析解密配置 JSON 失败: %w", err)
	}
	return out, nil
}

func MaskSecretValue(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) <= 8 {
		return "********"
	}
	// Strip PEM headers for cleaner preview
	if strings.Contains(v, "BEGIN ") {
		lines := strings.Split(v, "\n")
		var body strings.Builder
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "-----") {
				body.WriteString(line)
			}
		}
		raw := body.String()
		if len(raw) > 8 {
			return raw[:4] + "****" + raw[len(raw)-4:]
		}
		return "********"
	}
	return v[:4] + "****" + v[len(v)-4:]
}

func ParseRSAPrivateKey(value string) (*rsa.PrivateKey, error) {
	der, ok := decodePEMOrBase64(value)
	if !ok {
		return nil, errors.New("RSA 私钥 PEM 或 Base64 格式无效")
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("RSA 私钥必须为 PKCS#1 或 PKCS#8 格式")
}

func ParseRSAPublicKey(value string) (*rsa.PublicKey, error) {
	der, ok := decodePEMOrBase64(value)
	if !ok {
		return nil, errors.New("RSA 公钥 PEM 或 Base64 格式无效")
	}
	if key, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return key, nil
	}
	if cert, err := x509.ParseCertificate(der); err == nil {
		if rsaKey, ok := cert.PublicKey.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	return nil, errors.New("RSA 公钥或证书格式无效")
}

func decodePEMOrBase64(value string) ([]byte, bool) {
	normalized := strings.TrimSpace(value)
	if block, _ := pem.Decode([]byte(normalized)); block != nil {
		return block.Bytes, true
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(normalized), ""))
	if err != nil || len(decoded) == 0 {
		return nil, false
	}
	return decoded, true
}

func RSASHA256Sign(privateKey *rsa.PrivateKey, content []byte) (string, error) {
	digest := sha256.Sum256(content)
	sig, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func RSASHA256Verify(publicKey *rsa.PublicKey, content []byte, signature string) error {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return fmt.Errorf("签名不是有效 Base64: %w", err)
	}
	digest := sha256.Sum256(content)
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], decoded); err != nil {
		return errors.New("RSA2 (SHA256WithRSA) 签名验证失败")
	}
	return nil
}

func MD5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func ConstantTimeHexEquals(actual, expected string) bool {
	a := strings.ToLower(strings.TrimSpace(actual))
	b := strings.ToLower(strings.TrimSpace(expected))
	return a != "" && len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func FormatFenToYuan(fen int64) string {
	return fmt.Sprintf("%d.%02d", fen/100, fen%100)
}

func ParseYuanToFen(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "-") {
		return 0, errors.New("金额无效")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 {
		return 0, errors.New("金额小数格式无效")
	}
	yuan, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || yuan < 0 || yuan > (1<<62)/100 {
		return 0, errors.New("金额整数部分无效")
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > 2 {
		return 0, errors.New("金额精度不能超过分")
	}
	fraction += strings.Repeat("0", 2-len(fraction))
	fen := int64(0)
	if fraction != "" {
		fen, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil || fen < 0 {
			return 0, errors.New("金额小数部分无效")
		}
	}
	return yuan*100 + fen, nil
}

func ParseFormOrJSONParams(rawBody []byte) (url.Values, error) {
	trimmed := strings.TrimSpace(string(rawBody))
	if trimmed == "" {
		return nil, errors.New("通知内容为空")
	}
	if strings.HasPrefix(trimmed, "{") {
		dec := json.NewDecoder(strings.NewReader(trimmed))
		dec.UseNumber()
		var obj map[string]any
		if err := dec.Decode(&obj); err != nil {
			return nil, fmt.Errorf("JSON 通知解析失败: %w", err)
		}
		vals := url.Values{}
		for k, v := range obj {
			if k == "" || v == nil {
				continue
			}
			switch tv := v.(type) {
			case string:
				vals.Set(k, tv)
			case json.Number:
				vals.Set(k, tv.String())
			case bool:
				vals.Set(k, strconv.FormatBool(tv))
			default:
				vals.Set(k, fmt.Sprint(tv))
			}
		}
		return vals, nil
	}
	return url.ParseQuery(trimmed)
}

func RandomHex(size int) string {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		sum := sha256.Sum256([]byte(strconv.FormatInt(int64(size), 10)))
		return hex.EncodeToString(sum[:size])
	}
	return hex.EncodeToString(b)
}

func FirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func TruncateUTF8(value string, limit int) string {
	value = strings.TrimSpace(value)
	for len([]byte(value)) > limit {
		runes := []rune(value)
		value = string(runes[:len(runes)-1])
	}
	return value
}
