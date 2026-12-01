// Package licensecode 提供授权卡密（CDK）的格式解析与签名校验。
//
// 【重要】本文件是从客户端项目 internal/licensecode/licensecode.go 原样复制而来，
// 目的是让发卡工具不依赖整个客户端仓库即可独立运行。
// 如果客户端那边改了卡密格式或功能位表（featureBits），请把那边的改动同步过来，
// 否则这里签出来的卡可能和客户端对不上。
//
// 客户端与服务端共用同一份实现：
//   - v3：Ed25519 非对称签名，客户端/服务端只持有公钥，无法伪造
//   - v2：旧的 HMAC-SHA256 对称签名，仅保留向后兼容
package licensecode

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	V3Prefix       = "STZB3"
	V3Version      = 3
	V3PayloadBytes = 6
	V3BodyChars    = 112
	V3GroupSize    = 4

	V2Prefix       = "STZB"
	V2Version      = 2
	V2PayloadBytes = 12
	V2SignatureLen = 6
	V2Salt         = "stzb-helper-feature-cdk-20260603"

	MaxDurationDays = 3650
)

// PublicKeyHex 是生产环境 Ed25519 公钥，对应本文件夹里的私钥 license_private_key.b64。
// 这串必须和客户端 internal/licensecode/licensecode.go 里的 PublicKeyHex 完全一致，
// 客户端才认本工具签发的卡。换私钥（重新 keygen）后，这里和客户端都要同步更新。
var PublicKeyHex = "1d2c4c1247179e9fc99349fe0c36931a83e19bb15c2b2dc3b3ca07a11b89e906"

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// 功能位表。
var featureBits = []struct {
	Key  string
	Bit  uint8
	Name string
}{
	{"book", 1, "主公簿"},
	{"battlecall", 2, "战役叫阵"},
	{"chat", 4, "聊天窗口"},
	{"mumu-automation", 8, "MuMu 自动拉战报"},
	{"ops-tools", 16, "运维工具"},
	{"tile-info", 32, "21 地块信息"},
}

// Info 是解析后的卡密内容。
type Info struct {
	Code         string   `json:"code"`
	Kind         string   `json:"kind"` // v3 / v2
	Version      int      `json:"version"`
	Mask         uint8    `json:"mask"`
	FeatureKeys  []string `json:"feature_keys"`
	DurationDays int      `json:"duration_days"`
	IssuedAt     int64    `json:"issued_at"`
}

func KeysFromMask(mask uint8) []string {
	keys := make([]string, 0, len(featureBits))
	for _, item := range featureBits {
		if mask&item.Bit != 0 {
			keys = append(keys, item.Key)
		}
	}
	return keys
}

func MaskFromKeys(keys []string) (uint8, error) {
	var mask uint8
	for _, key := range keys {
		found := false
		for _, item := range featureBits {
			if item.Key == strings.TrimSpace(key) {
				mask |= item.Bit
				found = true
				break
			}
		}
		if !found {
			return 0, fmt.Errorf("unknown feature %q", key)
		}
	}
	if mask == 0 {
		return 0, fmt.Errorf("no feature selected")
	}
	return mask, nil
}

func normalizeDuration(days int) (int, error) {
	if days <= 0 {
		return 0, fmt.Errorf("duration days must be greater than 0")
	}
	if days > MaxDurationDays {
		return 0, fmt.Errorf("duration days must be less than or equal to %d", MaxDurationDays)
	}
	return days, nil
}

func compact(code string) string {
	upper := strings.ToUpper(strings.TrimSpace(code))
	var b strings.Builder
	b.Grow(len(upper))
	for _, ch := range upper {
		if (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') {
			b.WriteRune(ch)
		}
	}
	return b.String()
}

func group(body string, size int) string {
	parts := make([]string, 0, len(body)/size+1)
	for i := 0; i < len(body); i += size {
		end := i + size
		if end > len(body) {
			end = len(body)
		}
		parts = append(parts, body[i:end])
	}
	return strings.Join(parts, "-")
}

// IsV3 判断字符串是否 v3 卡密。
func IsV3(code string) bool {
	return strings.HasPrefix(compact(code), V3Prefix)
}

// FormatV3 把 70 字节原始数据编码成 STZB3-XXXX-... 形式。
func FormatV3(raw []byte) string {
	return V3Prefix + "-" + group(base32NoPad.EncodeToString(raw), V3GroupSize)
}

// BuildV3Payload 生成 v3 明文部分（6 字节）。
func BuildV3Payload(mask uint8, days int) ([]byte, error) {
	days, err := normalizeDuration(days)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, V3PayloadBytes)
	payload[0] = V3Version
	payload[1] = mask
	binary.BigEndian.PutUint16(payload[2:4], uint16(days))
	if _, err := rand.Read(payload[4:6]); err != nil {
		return nil, err
	}
	return payload, nil
}

// SignV3 用私钥签名并返回完整卡密。仅生成端（你的电脑）使用。
func SignV3(mask uint8, days int, privateKey ed25519.PrivateKey) (string, error) {
	payload, err := BuildV3Payload(mask, days)
	if err != nil {
		return "", err
	}
	signature := ed25519.Sign(privateKey, payload)
	return FormatV3(append(payload, signature...)), nil
}

// DecodeV3WithKey 用指定公钥校验 v3 卡密。
func DecodeV3WithKey(code, publicKeyHex string) (*Info, error) {
	body := compact(code)
	if !strings.HasPrefix(body, V3Prefix) {
		return nil, fmt.Errorf("invalid CDK format")
	}
	body = strings.TrimPrefix(body, V3Prefix)
	if len(body) != V3BodyChars {
		return nil, fmt.Errorf("invalid CDK format")
	}
	raw, err := base32NoPad.DecodeString(body)
	if err != nil {
		return nil, fmt.Errorf("invalid CDK payload")
	}
	if len(raw) != V3PayloadBytes+ed25519.SignatureSize {
		return nil, fmt.Errorf("invalid CDK length")
	}
	pubRaw, err := hex.DecodeString(strings.TrimSpace(publicKeyHex))
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("license public key invalid")
	}
	payload, signature := raw[:V3PayloadBytes], raw[V3PayloadBytes:]
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), payload, signature) {
		return nil, fmt.Errorf("CDK signature mismatch")
	}
	if payload[0] != V3Version {
		return nil, fmt.Errorf("unsupported CDK version")
	}
	keys := KeysFromMask(payload[1])
	if len(keys) == 0 {
		return nil, fmt.Errorf("CDK does not include any feature")
	}
	days := int(binary.BigEndian.Uint16(payload[2:4]))
	days, err = normalizeDuration(days)
	if err != nil {
		return nil, err
	}
	return &Info{
		Code:         FormatV3(raw),
		Kind:         "v3",
		Version:      V3Version,
		Mask:         payload[1],
		FeatureKeys:  keys,
		DurationDays: days,
	}, nil
}

// DecodeV3 用内置公钥校验 v3 卡密。
func DecodeV3(code string) (*Info, error) {
	return DecodeV3WithKey(code, PublicKeyHex)
}

// DecodeV2 校验旧版 HMAC 卡密（仅兼容用途）。
func DecodeV2(code string) (*Info, error) {
	body := compact(code)
	if !strings.HasPrefix(body, V2Prefix) || strings.HasPrefix(body, V3Prefix) {
		return nil, fmt.Errorf("invalid CDK format")
	}
	body = strings.TrimPrefix(body, V2Prefix)
	expectedHexLen := (V2PayloadBytes + V2SignatureLen) * 2
	if len(body) != expectedHexLen {
		return nil, fmt.Errorf("invalid CDK format")
	}
	raw, err := hex.DecodeString(body)
	if err != nil {
		return nil, fmt.Errorf("invalid CDK payload")
	}
	payload, signature := raw[:V2PayloadBytes], raw[V2PayloadBytes:]
	mac := hmac.New(sha256.New, []byte(V2Salt))
	mac.Write(payload)
	if !hmac.Equal(signature, mac.Sum(nil)[:V2SignatureLen]) {
		return nil, fmt.Errorf("CDK signature mismatch")
	}
	if payload[0] != V2Version {
		return nil, fmt.Errorf("unsupported CDK version")
	}
	keys := KeysFromMask(payload[1])
	if len(keys) == 0 {
		return nil, fmt.Errorf("CDK does not include any feature")
	}
	days := int(binary.BigEndian.Uint16(payload[2:4]))
	days, err = normalizeDuration(days)
	if err != nil {
		return nil, err
	}
	return &Info{
		Code:         V2Prefix + "-" + group(strings.ToUpper(hex.EncodeToString(raw)), 4),
		Kind:         "v2",
		Version:      V2Version,
		Mask:         payload[1],
		FeatureKeys:  keys,
		DurationDays: days,
		IssuedAt:     int64(binary.BigEndian.Uint32(payload[4:8])),
	}, nil
}

// Decode 自动识别 v3 / v2。
func Decode(code string) (*Info, error) {
	if IsV3(code) {
		return DecodeV3(code)
	}
	return DecodeV2(code)
}
