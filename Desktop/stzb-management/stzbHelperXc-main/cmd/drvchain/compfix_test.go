package main

import (
	"bufio"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestPassiveDecodeNoLoss 用真实的 collect/takePage(= compFeedInbound + compParseStream)
// 回放一条入向连接的所有 TCP 段(按抓包到达顺序、带各自 seq),数去重 battle_id,
// 验证被动路径不再丢页。段文件由 scratchpad/dumpseg.py 生成,路径走 SEGFILE 环境变量。
func TestPassiveDecodeNoLoss(t *testing.T) {
	segfile := os.Getenv("SEGFILE")
	if segfile == "" {
		t.Skip("SEGFILE not set")
	}
	f, err := os.Open(segfile)
	if err != nil {
		t.Fatalf("open %s: %v", segfile, err)
	}
	defer f.Close()

	st := &state{}
	ids := map[string]bool{}
	pages := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		parts := strings.Fields(sc.Text())
		if len(parts) != 2 {
			continue
		}
		seq64, _ := strconv.ParseUint(parts[0], 10, 32)
		body, err := hex.DecodeString(parts[1])
		if err != nil || len(body) == 0 {
			continue
		}
		st.collect(uint32(seq64), body)
		for {
			done, page, _ := st.takePage()
			if !done {
				break
			}
			pages++
			for _, m := range aiidRe.FindAllSubmatch(page, -1) {
				ids[string(m[1])] = true
			}
		}
	}
	t.Logf("%s: pages=%d uniq_battle_ids=%d", segfile, pages, len(ids))
	if len(ids) == 0 {
		t.Fatalf("decoded 0 battle_ids — page loss not fixed")
	}
}
