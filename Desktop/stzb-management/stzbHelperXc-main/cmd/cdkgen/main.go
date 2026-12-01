// cdkgen 是 v3（Ed25519 非对称）授权卡密的离线签发工具。
//
// 设计原则：私钥只在你这台机器上，客户端只内置公钥。这样即使别人拿到
// 分发出去的程序，也没有私钥，无法自己签发卡密——这是 v3 相对 v2 的核心优势。
//
// 三个子命令：
//
//	keygen   生成一对新的 Ed25519 密钥；私钥写入 license_private_key.b64，
//	         同时打印要粘到客户端 licensecode.go 的公钥。
//	issue    用私钥签发若干张卡；可指定功能、天数、数量。
//	pubkey   从私钥文件反推公钥（校对客户端是否需要重新构建时用）。
//
// 用法示例：
//
//	go run ./cmd/cdkgen keygen
//	go run ./cmd/cdkgen issue -features all -days 365 -count 5
//	go run ./cmd/cdkgen issue -features book,chat,tile-info -days 30 -count 10 -out cards.txt
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"stzbHelper/internal/licensecode"
)

const defaultKeyFile = "license_private_key.b64"

// newFlagSet 建一个遇错即退出、出错时打印本命令用法的 FlagSet。
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	fs.Usage = usage
	return fs
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = cmdKeygen(os.Args[2:])
	case "issue":
		err = cmdIssue(os.Args[2:])
	case "pubkey":
		err = cmdPubkey(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "未知子命令：%s\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误：%v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `cdkgen —— v3 授权卡密离线签发工具

子命令：
  keygen [-out FILE] [-force]
        生成新的 Ed25519 密钥对，私钥写入文件（默认 license_private_key.b64），
        并打印对应公钥。换了新密钥后，客户端必须用新公钥重新构建。

  issue [-key FILE] [-features LIST] [-days N] [-count N] [-out FILE]
        用私钥签发卡密。
        -features  逗号分隔的功能键，或 all 表示全部；可用功能见下。
        -days      有效天数（1-3650，激活后才开始计时），默认 365。
        -count     张数（1-200），默认 1。
        -out       把卡号另存到文件（每行一张），不传则只打印到屏幕。

  pubkey [-key FILE]
        从私钥文件反推公钥十六进制串。

可用功能键：
`)
	for _, k := range allFeatureKeys() {
		fmt.Fprintf(os.Stderr, "  %s\n", k)
	}
}

// allFeatureKeys 直接从 licensecode 的功能位表派生，保证与客户端一致。
func allFeatureKeys() []string {
	keys := licensecode.KeysFromMask(0xFF)
	sort.Strings(keys)
	return keys
}

// ---- keygen ----

func cmdKeygen(args []string) error {
	fs := newFlagSet("keygen")
	out := fs.String("out", defaultKeyFile, "私钥输出文件")
	force := fs.Bool("force", false, "若文件已存在则覆盖")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if !*force {
		if _, err := os.Stat(*out); err == nil {
			return fmt.Errorf("文件 %s 已存在；换新密钥会让旧卡全部作废。确认要换请加 -force", *out)
		}
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("生成密钥失败：%w", err)
	}

	// 私钥以 base64 存放（64 字节完整私钥）。
	encoded := base64.StdEncoding.EncodeToString(priv)
	if err := os.WriteFile(*out, []byte(encoded+"\n"), 0600); err != nil {
		return fmt.Errorf("写入私钥失败：%w", err)
	}

	pubHex := hex.EncodeToString(pub)
	abs, _ := filepath.Abs(*out)
	fmt.Printf("✅ 已生成新密钥对\n")
	fmt.Printf("私钥文件：%s （务必保密、离线备份，绝不要放进客户端或提交到 git）\n", abs)
	fmt.Printf("公钥 hex：%s\n\n", pubHex)
	fmt.Printf("下一步：把客户端 internal/licensecode/licensecode.go 里的 PublicKeyHex 改成上面这串：\n")
	fmt.Printf("    var PublicKeyHex = \"%s\"\n", pubHex)
	fmt.Printf("然后重新构建并分发客户端，之后用 issue 签发的卡才会被它认可。\n")
	return nil
}

// ---- issue ----

func cmdIssue(args []string) error {
	fs := newFlagSet("issue")
	keyFile := fs.String("key", defaultKeyFile, "私钥文件")
	features := fs.String("features", "", "逗号分隔的功能键，或 all")
	days := fs.Int("days", 365, "有效天数（1-3650）")
	count := fs.Int("count", 1, "签发张数（1-200）")
	out := fs.String("out", "", "把卡号另存到文件（每行一张）")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*features) == "" {
		return fmt.Errorf("必须用 -features 指定功能，例如 -features all 或 -features book,chat")
	}
	if *count < 1 || *count > 200 {
		return fmt.Errorf("张数必须在 1-200 之间")
	}

	keys, err := resolveFeatures(*features)
	if err != nil {
		return err
	}
	mask, err := licensecode.MaskFromKeys(keys)
	if err != nil {
		return err
	}

	priv, err := loadPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	pubHex := hex.EncodeToString(priv.Public().(ed25519.PublicKey))

	codes := make([]string, 0, *count)
	for i := 0; i < *count; i++ {
		code, err := licensecode.SignV3(mask, *days, priv)
		if err != nil {
			return fmt.Errorf("签发失败：%w", err)
		}
		// 自检：确保用对应公钥能解码回来，避免发出废卡。
		if _, err := licensecode.DecodeV3WithKey(code, pubHex); err != nil {
			return fmt.Errorf("签发自检失败（卡无法被公钥解码）：%w", err)
		}
		codes = append(codes, code)
	}

	fmt.Printf("功能：%s\n有效天数：%d（激活后开始计时）\n张数：%d\n", strings.Join(keys, ", "), *days, *count)
	if !strings.EqualFold(pubHex, licensecode.PublicKeyHex) {
		fmt.Printf("\n⚠️ 注意：此私钥对应的公钥与客户端内置公钥不一致。\n")
		fmt.Printf("   私钥公钥：%s\n   客户端内置：%s\n", pubHex, licensecode.PublicKeyHex)
		fmt.Printf("   这些卡只有在客户端改用上面「私钥公钥」重新构建后才能激活。\n")
	}
	fmt.Println("\n卡号：")
	for _, c := range codes {
		fmt.Println("  " + c)
	}

	if strings.TrimSpace(*out) != "" {
		if err := os.WriteFile(*out, []byte(strings.Join(codes, "\n")+"\n"), 0600); err != nil {
			return fmt.Errorf("写入 %s 失败：%w", *out, err)
		}
		abs, _ := filepath.Abs(*out)
		fmt.Printf("\n已保存到：%s\n", abs)
	}
	return nil
}

// ---- pubkey ----

func cmdPubkey(args []string) error {
	fs := newFlagSet("pubkey")
	keyFile := fs.String("key", defaultKeyFile, "私钥文件")
	if err := fs.Parse(args); err != nil {
		return err
	}
	priv, err := loadPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	pubHex := hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	fmt.Printf("公钥 hex：%s\n", pubHex)
	if strings.EqualFold(pubHex, licensecode.PublicKeyHex) {
		fmt.Println("与客户端内置公钥一致：签发的卡无需重新构建客户端即可激活。")
	} else {
		fmt.Println("与客户端内置公钥不一致：需用此公钥重新构建客户端。")
	}
	return nil
}

// ---- 公用 ----

func resolveFeatures(spec string) ([]string, error) {
	if strings.EqualFold(strings.TrimSpace(spec), "all") {
		return allFeatureKeys(), nil
	}
	parts := strings.Split(spec, ",")
	keys := make([]string, 0, len(parts))
	for _, p := range parts {
		if k := strings.TrimSpace(p); k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("未解析到任何功能键")
	}
	return keys, nil
}

// loadPrivateKey 读取 base64 私钥文件，兼容 64 字节完整私钥与 32 字节种子。
func loadPrivateKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取私钥 %s 失败：%w（没有就先运行 keygen）", path, err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, fmt.Errorf("私钥不是合法 base64：%w", err)
	}
	switch len(raw) {
	case ed25519.PrivateKeySize: // 64 字节
		return ed25519.PrivateKey(raw), nil
	case ed25519.SeedSize: // 32 字节种子
		return ed25519.NewKeyFromSeed(raw), nil
	default:
		return nil, fmt.Errorf("私钥长度 %d 字节非法（应为 32 或 64）", len(raw))
	}
}
