// drvchain 在驱动层接管「同盟战报」取页链路：客户端的帧照常放行（seq 按累计
// 插入量平移，下行 ack 反向平移）；抓到第一帧客户端的 cmd=92 后，用它的
// token/帧头做模板，之后自己按游标链不断发 92：收到回包 → 解压 → 取本页最小
// aiid → 下一页游标 = 最小 aiid - 1 → 立刻再发一帧。页与页之间只隔一个回包往返。
package main

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	wdDLL     = syscall.NewLazyDLL(`C:\Users\User\Desktop\moneyyyy\wd\WinDivert.dll`)
	procOpen     = wdDLL.NewProc("WinDivertOpen")
	procRecv     = wdDLL.NewProc("WinDivertRecv")
	procSend     = wdDLL.NewProc("WinDivertSend")
	procClose    = wdDLL.NewProc("WinDivertClose")
	procSetParam = wdDLL.NewProc("WinDivertSetParam")
)

const (
	serverPort      = 8001
	frameHeaderSize = 57
)

var (
	// 战报 id 在 battle_id 字段里；aiid 是 "0,0," 这种字符串，不能当游标。
	aiidRe   = regexp.MustCompile(`"battle_id"\s*:\s*(\d+)`)
	timeRe   = regexp.MustCompile(`"time"\s*:\s*(\d{9,11})`)
	payloadF = "[[1,2],[1,3],[-1],%d,%d]"
)

type state struct {
	holdUntil time.Time
	held      [][]byte
	heldSeq   []uint32
	outIP     []byte
	outTCP    []byte
	outSeen   int
	dupN      int
	outAddr   []byte
	mu        sync.Mutex

	// 研测：把所有非 92 的入向帧也攒下来落盘（STZB_DUMP_ALL），
	// 用来判断服务端是否还通过别的命令下发战报数据。
	allBuf []byte

	// 起始位置比截止时间还旧时（游戏列表停在很久以前），只跳一次最新页，
	// 否则会「拿到一页旧数据 → 判定完成 → 退出 → 被守护拉起」无限循环。
	jumpedTop bool

	ipHdr  []byte // 客户端那帧的 IP 头（20 字节）
	tcpHdr []byte // 客户端那帧的 TCP 头（20 字节）
	tpl    []byte // 客户端那帧的完整游戏帧（57 字节头 + 请求体）
	ackHdr []byte // 客户端 cmd=90009（签收）的 57 字节头
	tsAck  uint32 // 90009 自己的 ts 基数

	lastTS uint32
	appSeq uint32

	// 客户端最近一帧的真实应用层 seq/ts：插入帧必须以它们为基址续上，
	// 否则服务端把连接判为异常并 RST（实测插入后 ~4 秒被踢、客户端疯狂重连）。
	newestAppSeq uint32
	outKey       uint16
	cliAppSeq    uint32
	cliTS        uint32
	prevCliTS    uint32
	tsDelta      int32
	seqSeeded    bool
	tsSeeded     bool
	// liveHdr 是客户端「此刻」任意一帧的 57 字节帧头（含本会话 token）。
	// 老模板 tpl_live.hex 的 token 是上个会话的，服务端会当成非法 token 直接不理，
	// 所以插入帧的帧头必须实时刷新成本会话的这一份。
	liveHdr []byte

	base      uint32
	hasBase   bool
	shift     uint32
	multiSent int
	clientEnd uint32
	clientAck uint32

	cursor   int64
	chainCur int64
	// cli92 是客户端自己发出的最后一帧 92 的完整字节（含载荷），STZB_INS_RAW 原样重放用。
	cli92   []byte
	rawSent bool
	// serial 模式：一次只放一帧，等回包再发下一帧（游标 = 上一页最小 id）。
	needSend  bool
	pendingAt time.Time
	// appShift：我们插入的帧占用了多少个应用层序号。客户端后续帧的 appseq 要整体加这个数，
	// 否则服务端看到同一个 appseq 两次不同内容，会直接 RST 掉连接。
	appShift    uint32
	replPending bool
	shardCur    []int64
	shardSeeded bool
	fireN       int
	lastShard   int
	replAt      time.Time
	upper       int64
	outN        int
	maxOut      int
	retries     int
	inserted    int
	replaced    int

	// A1：上次改写真正发出的 (target, upper)。同一对重复问，服务端只答第一次，
	// 后续静默丢弃（11-23 01:11 实测 171/399 次改写没有任何回包）。
	lastAsk      int64
	lastAskUpper int64
	lastAskAt    time.Time
	// A2：上一页实测跨度（max-min），空页时按它退，而不是固定 -74。
	lastSpan int64
	// A3：客户端重传帧识别（同一 appseq 连发多帧），只改写第一帧。
	lastASeq   uint32
	lastASeqAt time.Time

	buf       []byte
	expectLen int
	// pageRaws：被动路径的已解出 92 页队列（原始压缩帧，含帧头）。
	// 2026-11-30：旧 collect/takePage 只认「TCP 段开头的单帧」，段内打包多帧、
	// 92 页跟在非 92 推送帧后面、或帧头跨段时都会丢页。改为走 compFeedInbound(seq 重组)
	// + compParseStream(92+zlib 锚点)把一段里的所有页取全、入队，takePage 逐页弹出。
	pageRaws [][]byte

	// comp 模式：忠实复刻竞品抓包实测的链路（见 HANDOFF 2026-11-26 竞品机制）。
	// 全局 appseq 计数器：出向每一帧（客户端帧或我们插的帧）都改写成连续 +1 的号，
	// 这样服务端看到的 appseq 严格单调连续——抓包里客户端 90009 与插入 92 正是 step-1 交替。
	compSeq       uint32
	compSeeded    bool
	// compSeqBySeq：客户端原生 seq → 已分配的 appseq。客户端重传同一段(同 native seq)时
	// 必须复用原 appseq,不能再 compSeq++ 给新号——否则同一字节位置出现两个不同 appseq,
	// 服务端判为矛盾、停止 ack、整条自驱冻死(2026-11-27 埋点实锤:重传的 90009 拿到新 appseq)。
	compSeqBySeq map[uint32]uint32
	// compLockSeq:锁定时的客户端字节前沿(= 锁定帧的 clientEnd)。native seq < 它的帧,
	// 是锁定前就已发出的老段;它带着客户端原始 appseq、服务端锁定前已按原号收过,
	// relock 清了 compSeqBySeq 后查不到原号,绝不能重写成我方当前号(偏大)——否则流的
	// 靠前位置冒出一个大 appseq → 倒挂/重号 → 服务端停 ack、整条报表流 stall(§17 实锤)。
	compLockSeq uint32
	// taken:STZB_TAKEOVER=1 下,客户端已 FIN/RST 关掉这条报表连接,我方把它"接管"成影子连接
	// (服务端不知道该关、靠心跳续命,我方独占注入+自驱)。接管后:不 relock、入向不回放给
	// 客户端 OS(隔离)、由我方给服务端发 ACK。客户端已退场,这条连接上再无客户端帧 → appseq
	// 纯我方序列、无并发倒挂。目标:复刻竞品"一条连接用到底"的高吞吐。
	taken bool
	// UI 活动帧复刻(STZB_UIKEEP=1):竞品实抓(comp_live2.pcap)实证——服务端靠"用户正活跃在
	// 战报页"的遥测帧保持供报模式。885={"uiName":"ReportProfileView",...}(开报表页),7041 配套;
	// 694+90006 每 ~60s 一对(周期"还在看")。我方从不发 → 停手后服务端停答、连接转冷。这里存下
	// 客户端这些帧当模板,锁定后补发 885/7041、自驱期周期补发 694/90006,把服务端骗在供报模式。
	uiTpl      map[uint32][]byte // cmd -> 最近一帧完整模板
	uiOpenedAt time.Time         // 最近一次补发 885/7041 的时间(本连接)
	uiKeepAt   time.Time         // 最近一次补发 694/90006 的时间
	// 围栏串行注入(STZB_FENCE=1,仿竞品 enhanced_capture_protocol 的状态机):
	// Ready→AwaitingResponse→(解页)→Ready。严格一次一个请求、只在客户端安静(fence)时注入、
	// 关看门狗乱重发、按节奏推进,避免和客户端帧抢序污染连接(竞品不坏游戏的关键)。
	lastClientFrame time.Time // 最近一个客户端 magic 帧的时间(围栏:安静才注入)
	fenceSentAt     time.Time // 本次注入发出时间(超时判定)
	compTS        uint32
	compReady     bool      // 见过客户端活动连接、帧头可用
	compWaitReply bool      // 已插一帧，等它的回包
	compWaitAck   bool      // 已收回包，等客户端对这页发 90009 签收后再插下一帧
	compLastAt    time.Time // 最近一次插帧时间（卡死重试用）
	lastMsgID     uint32    // 最近解出一页的 msgID，供保活心跳(90009)复用签收
	lastInjCursor int64     // 上次注入请求的游标(反刷屏:服务端对同一游标只答一次)
	lastInjCount  int       // 同一游标已问次数
	compFirst     bool      // 首帧已发（首帧游标=0 取最新页）
	compCapped    bool      // 已达 STZB_MAX_INJECT 上限（只打印一次）
	// 位置相关的 shift 映射：每插一帧记一个断点 {end=插入帧在服务端流里的结束位置, cum=到此为止累计插入字节}。
	// 下行 ack 要按「被确认的那段数据当时的 shift」反向平移，而不是一律减总 shift——
	// 否则两帧之间那段客户端数据的 ack 会被多减，客户端判定丢包重传 → 连接死掉。
	shiftPts []shiftPt
	// compInsPts：出向用。每插一帧记 {end=插入时客户端原生 seq 前沿, cum=累计插入字节}。
	// 出向客户端帧的 seq 平移量,要按"它原生 seq 之前插了多少字节"来算,不是一律加总 shift——
	// 否则客户端重传"插帧之前发过的老段"时会被多平移,正好压到我们插的帧上 → 连接失步(实锤)。
	compInsPts []shiftPt
	// 服务端发送水位：锁定连接上收到的最高 (服务端 seq + 长度)。竞品抓包实证：每插一帧 92 前
	// 都会把收到的服务端数据全部 ack 掉，插的帧 ack 带这个最新值。我们若沿用客户端那帧的旧 ack，
	// 它没覆盖「上一帧回包」的数据 → 服务端认为对端还没收到 → 卡住不回下一页（连插失败的真因）。
	compSrvAck    uint32
	compSrvSeeded bool
	// 入向按 seq 重组：服务端的大回包跨多个 TCP 段、网线上可能乱序到达。
	// 必须按 seq 拼成有序流再解帧,否则按到达顺序拼 → zlib 解压失败 → 回包解出 0 条。
	inExpSeq    uint32
	inExpSeeded bool
	inBuf       map[uint32][]byte // 乱序缓存:seq -> payload
	inStream    []byte            // 已排好序的入向字节流,按帧解析
	// pendingServerAcks:收到的非 92 服务端推送帧(5028/2100/2200/694 等)的 msgID,待发 90009 签收。
	// 竞品实证(comp_live2:90009 值 9/9 命中入向非 92 帧 msgID):服务端在报表流里穿插推这些帧,
	// 每个要客户端 90009 签收其 msgID,不签就按流控停发下一页——这是"答1个就停"的真因。
	pendingServerAcks []uint32
	// inAligned:compParseStream 是否已锚定到真帧边界。seed 多半落在帧中间,
	// 锚定前只认「92 页 + zlib 魔数」这个唯一无歧义的锚点、逐字节丢弃前面的垃圾;
	// 锚定后按长度走。relock 时清。
	inAligned bool

	pages int
	// prevMin：上一页的最小 id，用于校验链式推进是否连续（跳页告警）。
	prevMin int64
	// contig：连续模式（单分片），handleInbound 里据此关闭「空页跳段」。
	contig bool
	// 并行注入：lanes 是并行游标，pendCurs 是在途请求的游标队列（FIFO 对应回包）。
	lanes     []int64
	pendCurs  []int64
	paraN     int
	started   time.Time
	lastSent  time.Time
	lastReply time.Time
}

type shiftPt struct {
	end uint32 // 插入帧在服务端序列空间里的结束位置（insertSeq + 帧长）
	cum uint32 // 到此断点为止，累计已插入的字节数
}

// compShiftForAck 返回：服务端这个 ack 所确认的数据，当时对应多少累计 shift。
// shiftPts 按 end 递增，取 end<=ack 的最后一个 cum。
// compDecodeCursor 从客户端 92 帧里解出它请求的游标（载荷逐字节 XOR，键=帧头低字节 ts）。
// 载荷形如 [[1,2],[1,3],[-1],C,U]，倒数第二个数字就是游标 C。
func compDecodeCursor(body []byte) int64 {
	if len(body) <= frameHeaderSize {
		return 0
	}
	key := body[55]
	n := len(body) - frameHeaderSize
	pl := make([]byte, n)
	for i := 0; i < n; i++ {
		pl[i] = body[frameHeaderSize+i] ^ key
	}
	nums := digitRe.FindAllString(string(pl), -1)
	if len(nums) < 2 {
		return 0
	}
	v, err := strconv.ParseInt(nums[len(nums)-2], 10, 64)
	if err != nil || v < 1000 {
		return 0
	}
	return v
}

// compFeedInbound 按 seq 把入向段排序,追加到有序流 inStream。处理乱序/重传/重叠。
func (st *state) compFeedInbound(seq uint32, p []byte) {
	if len(p) == 0 {
		return
	}
	if !st.inExpSeeded {
		st.inExpSeq = seq
		st.inExpSeeded = true
	}
	d := int32(seq - st.inExpSeq)
	switch {
	case d == 0:
		st.inStream = append(st.inStream, p...)
		st.inExpSeq += uint32(len(p))
	case d > 0:
		if int(d) > 4<<20 { // 太超前,多半是另一个流/异常,丢弃
			return
		}
		if st.inBuf == nil {
			st.inBuf = map[uint32][]byte{}
		}
		if _, ok := st.inBuf[seq]; !ok {
			st.inBuf[seq] = append([]byte(nil), p...)
		}
		if len(st.inBuf) > 256 { // 防止无界增长
			st.inBuf = map[uint32][]byte{}
		}
		return
	default: // seq < 期望:重叠/重传,取未覆盖的尾部
		skip := int(-d)
		if skip < len(p) {
			st.inStream = append(st.inStream, p[skip:]...)
			st.inExpSeq += uint32(len(p) - skip)
		} else {
			// 整段都在当前流起点之前。关键(2026-11-28 实测):页的首段可能乱序/迟到,
			// seq 比我们 seed 的那段小 → 旧代码当重传丢掉 → 丢了帧头(92+zlib 锚点)→ 整页解不出。
			// 未对齐时,若这段能接到当前流头(seq+len == streamStart),前插回去,抓住帧头。
			if !st.inAligned && len(st.inStream) > 0 {
				streamStart := st.inExpSeq - uint32(len(st.inStream))
				end := seq + uint32(len(p))
				if int32(end-streamStart) >= 0 && int32(seq-streamStart) < 0 {
					take := int(streamStart - seq) // end>=streamStart 保证 take<=len(p)
					if take > 0 && take <= len(p) {
						pre := append([]byte(nil), p[:take]...)
						st.inStream = append(pre, st.inStream...) // 前插,流尾(inExpSeq)不动
					}
				}
			}
			return
		}
	}
	// 排掉缓存里现在变得连续的段
	for {
		seg, ok := st.inBuf[st.inExpSeq]
		if !ok {
			break
		}
		delete(st.inBuf, st.inExpSeq)
		st.inStream = append(st.inStream, seg...)
		st.inExpSeq += uint32(len(seg))
	}
}

// compHasZlib 判断一段 body 开头 8 字节内有没有 zlib 魔数(92 页载荷必带)。
func compHasZlib(b []byte) bool {
	for k := 0; k+1 < len(b) && k < 8; k++ {
		if b[k] == 0x78 && (b[k+1] == 0x9c || b[k+1] == 0x01 || b[k+1] == 0xda) {
			return true
		}
	}
	return false
}

// compParseStream 从有序流里逐帧解析,取出所有 cmd=92 的回包页(原始帧,含帧头)。
// 关键(2026-11-27):锁定后入向流很可能从「帧中间」起(seed 的 seq 不是帧边界),
// 旧代码只按长度跳,一旦错位(垃圾长度恰好落在合法范围)就一直错下去、解不出页。
// 改成每个帧边界都校验:92 页必须带 zlib 魔数;非 92 帧要求紧跟的下一帧头也合法。
// 不合法就逐字节重找,直到对齐到真正的帧边界(一旦对齐,后续帧自然对齐)。
func (st *state) compParseStream() [][]byte {
	var pages [][]byte
	s := st.inStream
	i := 0
	consumed := 0 // 只有 consumed 之前的字节可安全丢弃(已整帧解出的页 / 确认的锚点前垃圾)
	for i+8 <= len(s) {
		total := int(binary.BigEndian.Uint32(s[i:i+4])) + 4
		cmd := binary.BigEndian.Uint32(s[i+4 : i+8])
		lenOK := total >= 13 && total <= 1<<21

		// 未对齐:只认「92 页」这个锚点(它的 0x0000005c + zlib 魔数在垃圾里几乎不可能
		// 偶合)。非 92 的头一律跳过(我们只要 92 页)。
		if !st.inAligned && !(lenOK && cmd == 92) {
			i++
			continue
		}
		// 已对齐却出现非法长度(丢段/损坏导致漂移)→ 退回未对齐,重新找锚点。
		if st.inAligned && !lenOK {
			st.inAligned = false
			i++
			continue
		}
		// 92 帧随时校验 zlib 魔数(锚定 + 防丢段后静默漂移)。
		// 关键:只需帧头到 zlib 位(i+20)到齐即可判定,不必等整帧——
		// 这样即使"帧头合法的大帧还没收全",也不会在未对齐时 break 卡死。
		if cmd == 92 {
			if i+20 > len(s) {
				break // zlib 魔数位还没到,等更多字节
			}
			if !compHasZlib(s[i+16 : i+20]) {
				st.inAligned = false
				i++ // 不是真 92 帧(无 zlib),继续逐字节找
				continue
			}
			if !st.inAligned {
				consumed = i // 刚锚定:锚点前的字节(真垃圾)可丢
			}
			st.inAligned = true // 锚定/确认成功
		}
		if i+total > len(s) {
			break // 合法帧头,整帧还没收全,等更多字节
		}
		mid := binary.BigEndian.Uint32(s[i+8 : i+12])
		st.lastMsgID = mid // 保活心跳复用
		if cmd == 92 {
			pages = append(pages, append([]byte(nil), s[i:i+total]...))
		} else if cmd != 90008 && mid != 0 {
			// 非 92 服务端推送帧(5028/2100/2200/694 等,90008 心跳 msgid=0 除外):
			// 收集 msgID,由 compInbound 发 90009 签收(竞品实证:不签服务端就停发下一页)。
			st.pendingServerAcks = append(st.pendingServerAcks, mid)
			if len(st.pendingServerAcks) > 256 {
				st.pendingServerAcks = st.pendingServerAcks[len(st.pendingServerAcks)-64:]
			}
		}
		i += total
		consumed = i // 本帧已整帧消费
	}
	// 关键(2026-11-28):对齐前(consumed==0 且未对齐)保留整个缓冲——
	// 页的首段(带 92 锚点)可能乱序迟到,compFeedInbound 会把它前插回来;
	// 若这里像旧代码那样把扫过的 seg1..segN 丢掉,迟到的锚点段就无处可接、整页丢失。
	// 只在超限(纯垃圾/无 92 的连接)时留尾部防爆。
	if consumed > 0 {
		st.inStream = s[consumed:]
	} else if !st.inAligned && len(s) > 512<<10 {
		st.inStream = s[len(s)-64<<10:]
	}
	return pages
}

func compShiftForAck(pts []shiftPt, ack uint32) uint32 {
	var s uint32
	for _, p := range pts {
		if p.end <= ack {
			s = p.cum
		} else {
			break
		}
	}
	return s
}

var zeroMode bool
var stepMode bool
var fireMode int
var fireStep int64
var replaceMode bool
var multiMode bool
var serialMode bool
var compMode bool
var patchMode = os.Getenv("STZB_INS_PATCH") == "1"
var multiCmds = map[uint32]bool{}
var presetSeed []byte
var seedCursor int64
var sentCount int

var injMu sync.Mutex
var injBodies [][]byte

func rememberInjected(body []byte) {
	injMu.Lock()
	injBodies = append(injBodies, append([]byte(nil), body...))
	if len(injBodies) > 16 {
		injBodies = injBodies[len(injBodies)-16:]
	}
	injMu.Unlock()
}

func isOurs(body []byte) bool {
	injMu.Lock()
	defer injMu.Unlock()
	for _, b := range injBodies {
		if len(b) == len(body) && bytes.Equal(b, body) {
			return true
		}
	}
	return false
}

var sendDbg int

// listenOnly 纯监听：只抓不发给服务端（不注入 92、不签收、不重试），
// 用来测「被动常开能捡到多少战报」。
var listenOnly = os.Getenv("STZB_LISTEN_ONLY") == "1"

// compShadow：影子模式（默认开）。每个客户端真 92 后面只补恰好一帧——
// 这是抓包实证中唯一稳回包的位置。关掉流水线/90009触发/失败重发（那些打不中、还拖垮连接）。
// 吞吐 ≈ 2 × 客户端 92 频率，稳、全自动。要回到"连插攻坚"模式设 STZB_SHADOW=0。
var compShadow = os.Getenv("STZB_SHADOW") != "0"

func main() {
	capInit() // 纯抓包透传(STZB_CAPTURE 设了才生效)
	if len(os.Args) > 2 {
		switch os.Args[2] {
		case "zero":
			zeroMode = true
		case "step":
			stepMode = true
		case "replace":
			replaceMode = true
		case "serial":
			serialMode = true
		case "multi":
			multiMode = true
		case "comp":
			compMode = true
		}
	}
	if f := os.Getenv("STZB_TPL_FILE"); f != "" {
		if raw, err := os.ReadFile(f); err == nil {
			raw = bytes.TrimSpace(raw)
			if b, err2 := hex.DecodeString(strings.TrimSpace(string(raw))); err2 == nil && len(b) > frameHeaderSize {
				presetSeed = b
				fmt.Printf("预载模板：%d 字节（%s）\n", len(b), f)
			} else if len(raw) > frameHeaderSize {
				presetSeed = raw
				fmt.Printf("预载模板（原始）：%d 字节（%s）\n", len(raw), f)
			}
		}
	}

	if os.Getenv("STZB_MULTI") == "1" {
		multiMode = true
	}
	if multiMode {
		for _, p := range strings.Split(os.Getenv("STZB_MULTI_CMDS"), ",") {
			if v, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && v > 0 {
				multiCmds[uint32(v)] = true
			}
		}
		if len(multiCmds) == 0 {
			multiCmds[885] = true
		}
		fmt.Printf("多槽位模式：cmd=%v\n", multiCmds)
	}
	seconds := 120
	if len(os.Args) > 1 {
		if v, err := strconv.Atoi(os.Args[1]); err == nil && v > 0 {
			seconds = v
		}
	}
	ports := gamePorts()
	parts := make([]string, 0, len(ports)*2)
	for _, p := range ports {
		parts = append(parts, fmt.Sprintf("tcp.DstPort == %d", p), fmt.Sprintf("tcp.SrcPort == %d", p))
	}
	filter := strings.Join(parts, " or ")
	h, err := openDivert(filter)
	if err != nil {
		fmt.Printf("WinDivertOpen 失败: %v\n", err)
		os.Exit(1)
	}
	defer procClose.Call(h)
	if captureOnly {
		// 抓包:队列调到最大,防爆发(大量 1452 报表帧)溢出丢包。
		procSetParam.Call(h, 0, 16384)    // QUEUE_LENGTH 最大
		procSetParam.Call(h, 2, 33554432) // QUEUE_SIZE 32MB 最大
		procSetParam.Call(h, 1, 16000)    // QUEUE_TIME 最大
	}
	fmt.Printf("drvchain 启动：%ds fire=%d out_n=%d（帧头取任意客户端帧）\n", seconds, envMs("STZB_FIRE", 0), envMs("STZB_OUT_N", 4))

	var st state
	if v, err := strconv.ParseInt(os.Getenv("STZB_FIRST_CURSOR"), 10, 64); err == nil && v > 0 {
		st.cursor = v
	}
	fireMode = envMs("STZB_FIRE", 0)
	fireStep = int64(envMs("STZB_FIRE_STEP", 15))
	if fireMode > 0 && os.Getenv("STZB_OUT_N") == "" {
		st.maxOut = 16
	} else {
		st.maxOut = envMs("STZB_OUT_N", 4)
	}
	st.started = time.Now()
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	buf := make([]byte, 65535)
	addr := make([]byte, 128)
	if fireMode > 0 {
		go func() {
			tick := time.NewTicker(time.Duration(fireMode) * time.Millisecond)
			defer tick.Stop()
			for range tick.C {
				// 还没见过客户端真实帧时不知道 appseq/ts 基址，先不发，否则服务端踢连接。
				st.mu.Lock()
				okSeed := st.cliAppSeq != 0
				st.mu.Unlock()
				if !okSeed || listenOnly {
					continue
				}
				sendNext(h, addr, &st)
			}
		}()
	}
	go func() {
		for range time.Tick(15 * time.Millisecond) {
			st.mu.Lock()
			if len(st.held) == 0 || time.Now().Before(st.holdUntil) {
				st.mu.Unlock()
				continue
			}
			pkts := st.held
			seqs := st.heldSeq
			st.held = nil
			st.heldSeq = nil
			oaddr := append([]byte(nil), st.outAddr...)
			st.mu.Unlock()
			if len(oaddr) == 0 {
				continue
			}
			obsoleteSh := 0 // 保留：seq 已在入队时定死，这里不再叠加 shift
			_ = obsoleteSh
			for i, p := range pkts {
				out := clone(p)
				ihl := int(out[0]&0x0f) * 4
				binary.BigEndian.PutUint32(out[ihl+4:ihl+8], seqs[i])
				thl := int(out[ihl+12]>>4) * 4
				if off := ihl + thl; len(out) >= off+52 {
					st.mu.Lock()
					st.appSeq++
					as := st.appSeq
					st.mu.Unlock()
					binary.BigEndian.PutUint32(out[off+48:off+52], as)
				}
				fixChecksums(out)
				sendDivert(h, out, oaddr)
			}
		}
	}()

	// 保活心跳（2026-11-27）：自驱模式下锁定后周期性补发客户端级 90009 签收，
	// 让连接一直"热"。竞品抓包实证：客户端 90009 全程不断（370 个）、连接从不转冷；
	// 我方停手后客户端安静 → 连接转冷 → 服务端对注入的 92 零回包（逐字节比对已排除帧内容问题）。
	// 靠这个心跳给连接续命，复用上一页的 msgID 签收。STZB_HB_MS=0 关闭（对比用），默认 800ms；影子模式不开。
	go func() {
		hbMs := envMs("STZB_HB_MS", 800)
		if compShadow || hbMs <= 0 {
			return
		}
		d := time.Duration(hbMs) * time.Millisecond
		for range time.Tick(d) {
			if !time.Now().Before(deadline) {
				return
			}
			st.mu.Lock()
			ready := st.compReady && st.outKey != 0
			mid := st.lastMsgID
			idle := st.lastSent.IsZero() || time.Since(st.lastSent) > d
			oaddr := append([]byte(nil), st.outAddr...)
			st.mu.Unlock()
			// 仅在"连接空闲"时补心跳（有注入/客户端帧在流动时不插，免得添乱）。
			if ready && mid != 0 && idle && len(oaddr) > 0 {
				compSendAck(h, oaddr, &st, mid)
				if compDbg {
					compTrace(fmt.Sprintf("HB  keepalive 90009 msgID=%d", mid))
				}
			}
			// UI 活动保活:自驱中每 ~UIKEEP_MS(默认 55s)补发一对 694+90006(竞品实证的周期"还在看"),
			// 让服务端保持供报模式。只在已自驱(cursor>0)且模板已捕获时发。
			if os.Getenv("STZB_UIKEEP") == "1" && ready && len(oaddr) > 0 {
				st.mu.Lock()
				due := st.cursor > 0 && st.uiTpl != nil &&
					(st.uiKeepAt.IsZero() || time.Since(st.uiKeepAt) > time.Duration(envMs("STZB_UIKEEP_MS", 55000))*time.Millisecond)
				if due {
					st.uiKeepAt = time.Now()
				}
				st.mu.Unlock()
				if due {
					compInjectUI(h, oaddr, &st, 694)
					compInjectUI(h, oaddr, &st, 90006)
					if compDbg {
						compTrace("UIKEEP 周期补发 694+90006")
					}
				}
			}
		}
	}()

	// 围栏串行注入驱动(STZB_FENCE=1,仿竞品 enhanced_capture_protocol 状态机):
	// 严格一次一个请求、只在客户端安静(fence)时注入、按节奏推进、不乱重发——避免和客户端帧
	// 抢序污染连接。注入只由这里驱动(compOutbound 的触发在围栏模式下已关)。
	go func() {
		if os.Getenv("STZB_FENCE") != "1" || compShadow {
			return
		}
		quiesce := time.Duration(envMs("STZB_FENCE_QUIESCE_MS", 150)) * time.Millisecond
		timeout := time.Duration(envMs("STZB_FENCE_TIMEOUT_MS", 2500)) * time.Millisecond
		pace := time.Duration(envMs("STZB_FENCE_PACE_MS", 450)) * time.Millisecond
		for range time.Tick(25 * time.Millisecond) {
			if !time.Now().Before(deadline) {
				return
			}
			st.mu.Lock()
			ready := st.compReady && st.outKey != 0 && st.liveHdr != nil
			waiting := st.compWaitReply
			quiet := !st.lastClientFrame.IsZero() && time.Since(st.lastClientFrame) > quiesce
			sinceReply := time.Since(st.lastReply)
			sentAgo := time.Since(st.fenceSentAt)
			oaddr := append([]byte(nil), st.outAddr...)
			st.mu.Unlock()
			if !ready || len(oaddr) == 0 {
				continue
			}
			if waiting { // AwaitingResponse:超时清在途(容许推进),不在此重发同游标
				if sentAgo > timeout {
					st.mu.Lock()
					st.compWaitReply = false
					st.mu.Unlock()
					if compDbg {
						compTrace("FENCE 超时清在途")
					}
				}
				continue
			}
			// Ready:客户端安静(围栏)+ 距上次解页满节奏 → 严格注入一个
			if quiet && sinceReply > pace {
				st.mu.Lock()
				st.fenceSentAt = time.Now()
				st.mu.Unlock()
				compInject(h, oaddr, &st)
			}
		}
	}()

	if err := pcapInit(); err != nil {
		fmt.Printf("[Npcap] 发送通道不可用：%v（退回 WinDivert 发送）\n", err)
	}
	lastPrint := time.Now()

	for time.Now().Before(deadline) {
		var n uint32
		ok, _, _ := procRecv.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
			uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&addr[0])))
		if ok == 0 || n == 0 {
			continue
		}
		pkt := buf[:n]
		if captureOnly {
			// 纯抓包(SNIFF 模式):只落盘,不转发也不注入——原包已照常流过协议栈,
			// 与竞品自己的注入互不干扰。抓竞品真实双向字节流。
			capWrite(pkt)
			goto printStats
		}
		if compMode {
			if toServer(pkt) {
				compOutbound(h, pkt, addr, &st)
			} else {
				compInbound(h, pkt, addr, &st)
			}
			if os.Getenv("STZB_FENCE") != "1" {
				compWatchdog(h, addr, &st) // 围栏模式:不走看门狗乱重发,由 fence 驱动串行推进
			}
			goto printStats
		}
		if toServer(pkt) {
			handleOutbound(h, pkt, addr, &st)
		} else {
			handleInbound(h, pkt, addr, &st)
		}
		if !replaceMode && !listenOnly {
			watchdog(h, addr, &st)
		}
	printStats:

		if time.Since(lastPrint) > 5*time.Second {
			lastPrint = time.Now()
			st.mu.Lock()
			pages, cur, shift, ins := st.pages, st.cursor, st.shift, st.inserted
			st.mu.Unlock()
			el := time.Since(st.started).Seconds()
			rate := 0.0
			if el > 0 {
				rate = float64(pages) * 15 / el
			}
			fmt.Printf("[%s] 页=%d 插入=%d 游标=%d shift=%d 速率=%.1f 封/秒\n",
				time.Now().Format("15:04:05"), pages, ins, cur, shift, rate)
		}
	}
	st.mu.Lock()
	fmt.Printf("结束：页=%d 插入=%d shift=%d\n", st.pages, st.inserted, st.shift)
	st.mu.Unlock()
}

func handleOutbound(h uintptr, pkt, addr []byte, st *state) {
	st.mu.Lock()
	st.outSeen++
	n0 := st.outSeen
	st.mu.Unlock()
	if n0 <= 5 {
		dst := 0
		if len(pkt) >= 40 && pkt[0]>>4 == 4 {
			dst = int(pkt[16])<<24 | int(pkt[17])<<16 | int(pkt[18])<<8 | int(pkt[19])
		}
		fmt.Printf("[出向] #%d len=%d dst=%d\n", n0, len(pkt), dst)
	}
	if os.Getenv("STZB_DUP") == "1" {
		cp := append([]byte(nil), pkt...)
		okd := sendDivert(h, cp, addr)
		st.mu.Lock()
		st.dupN++
		st.mu.Unlock()
		if st.dupN <= 5 {
			fmt.Printf("[复制] 原包 %d 字节 ret=%v\n", len(cp), okd)
		}
	}
	seq, ok := tcpSeq(pkt)
	if !ok {
		sendDivert(h, pkt, st.sendAddr(addr))
		return
	}
	plen, _ := tcpPayloadLen(pkt)
	body, hasBody := tcpPayload(pkt)
	ack, _ := tcpAck(pkt)

	if hasBody && len(body) > 0 && isOurs(body) {
		sendDivert(h, pkt, st.sendAddr(addr))
		return
	}

	// 只认「真正扛游戏帧」的那条连接：重连风暴里会冒出大量半开连接（SYN 后立刻 FIN），
	// 它们没有游戏载荷却会抢走 outIP/outTCP，导致注入帧发到 ack=0 的假连接上被服务端丢弃。
	// 判据：载荷带 0xB056 magic；用 appseq 最大的那帧代表「最新活动连接」，客户端换连接也能自动跟上。
	sport := uint16(0)
	if len(pkt) >= 40 && pkt[0]>>4 == 4 && pkt[9] == 6 {
		ihl0 := int(pkt[0]&0x0f) * 4
		if len(pkt) >= ihl0+20 {
			sport = binary.BigEndian.Uint16(pkt[ihl0 : ihl0+2])
			if hasBody && len(body) >= frameHeaderSize && binary.BigEndian.Uint32(body[4:8]) == 0x0000B056 {
				aSeq := binary.BigEndian.Uint32(body[48:52])
				st.mu.Lock()
				if st.newestAppSeq == 0 || aSeq >= st.newestAppSeq || sport == st.outKey {
					st.newestAppSeq = aSeq
					st.outKey = sport
					if st.outAddr == nil && len(addr) > 0 {
						st.outAddr = append([]byte(nil), addr...)
					}
					st.outIP = append([]byte(nil), pkt[:ihl0]...)
					st.outTCP = append([]byte(nil), pkt[ihl0:ihl0+20]...)
					st.ipHdr = append([]byte(nil), pkt[:ihl0]...)
					st.tcpHdr = append([]byte(nil), pkt[ihl0:ihl0+20]...)
					if !st.hasBase {
						st.clientAck = ack
					}
					if seq+uint32(plen) > st.clientEnd {
						st.clientEnd = seq + uint32(plen)
					}
				}
				st.mu.Unlock()
			}
		}
	}

	// 记录客户端自己的应用层 seq/ts（拿原值，不受下面重编号影响），
	// 供插入帧续号；同时用客户端相邻两帧的 ts 差推断 ts 增减方向。
	if hasBody && len(body) >= 56 {
		as := binary.BigEndian.Uint32(body[48:52])
		tsv := binary.BigEndian.Uint32(body[52:56])
		st.mu.Lock()
		if len(body) >= frameHeaderSize && binary.BigEndian.Uint32(body[4:8]) == 0x0000B056 {
			st.liveHdr = append([]byte(nil), body[:frameHeaderSize]...)
			if os.Getenv("STZB_DBG") == "1" {
				fmt.Printf("[SEED] 帧头取自 cmd=%d appseq=%d ts=%d\n", binary.BigEndian.Uint32(body[44:48]), binary.BigEndian.Uint32(body[48:52]), binary.BigEndian.Uint32(body[52:56]))
			}
			// 原样记住客户端自己发出的整帧 92（含载荷），供 STZB_INS_RAW 一字不改重放。
			if binary.BigEndian.Uint32(body[44:48]) == 92 && len(body) > frameHeaderSize {
				// 优先记住 28 字节载荷（同盟列表，游标可改写）；个人页签 22 字节游标恒 0，改不动。
				if len(body) == frameHeaderSize+28 || len(st.cli92) != frameHeaderSize+28 {
					st.cli92 = append(st.cli92[:0], body...)
				}
				if serialMode {
					key := byte(binary.BigEndian.Uint32(body[52:56]) & 0xff)
					pl := make([]byte, len(body)-frameHeaderSize)
					for i := range pl {
						pl[i] = body[frameHeaderSize+i] ^ key
					}
					if nums := digitRe.FindAllString(string(pl), -1); len(nums) >= 2 {
						if v, err := strconv.ParseInt(nums[len(nums)-2], 10, 64); err == nil && v > 1000 && st.cursor == 0 {
							st.cursor = v
							st.needSend = true
							fmt.Printf("[serial] 拿到客户端游标 %d，开始串行翻页\n", v)
						}
					}
				}
				if patchMode && st.appShift > 0 {
					// 我们已插入 N 帧，客户端这帧的应用层序号整体往后挪 N，保持全局单调。
					binary.BigEndian.PutUint32(body[48:52],
						uint32(uint64(binary.BigEndian.Uint32(body[48:52]))+uint64(st.appShift)))
				}
			}
		}
		if st.prevCliTS != 0 {
			d := int64(tsv) - int64(st.prevCliTS)
			if d > -4096 && d < 4096 && d != 0 {
				st.tsDelta = int32(d)
			}
		}
		st.prevCliTS = tsv
		st.cliTS = tsv
		st.cliAppSeq = as
		st.mu.Unlock()
	}

	st.mu.Lock()
	// 只让选定连接推进字节水位；别的连接（重连风暴里的半开连接）不能污染注入用的 seq/ack。
	if st.outKey != 0 && sport == st.outKey {
		if !st.hasBase {
			st.clientAck = ack
		}
		if seq+uint32(plen) > st.clientEnd {
			st.clientEnd = seq + uint32(plen)
		}
	}
	shift := st.shift
	var seedBody []byte
	if hasBody && len(body) >= frameHeaderSize+6 && binary.BigEndian.Uint32(body[44:48]) == 92 && st.tpl == nil {
		seedBody = append([]byte(nil), body...)
	}
	if seedBody == nil && st.tpl == nil && presetSeed != nil && hasBody && len(body) >= frameHeaderSize {
		// 没等到客户端自己的 92 也能起链：用预存模板的帧头（token/ts/appseq），
		// IP/TCP 头取当前这条连接的真实值。
		seedBody = append([]byte(nil), presetSeed...)
	}
	st.mu.Unlock()

	// 暂停窗口：我们的注入帧还没被服务端受理时，先扣住客户端的上行数据帧，
	// 避免服务端先看到"被后移过"的客户端帧而形成字节缺口被永久缓冲。
	if hasBody && len(body) > 0 && !replaceMode {
		st.mu.Lock()
		holding := time.Now().Before(st.holdUntil)
		if holding {
			st.held = append(st.held, clone(pkt))
			// 入队那一刻就把「上线用的 seq」定死：此时的 shift 才是这帧在字节流里该占的位置。
			// 若等放行时再加当时的 shift，插入帧会把这一帧整体后移，二者重叠、并在插入帧前面
			// 留下永久空洞（exp3 实测：服务端 ack 死锁在 781468144 再也不前进）。
			st.heldSeq = append(st.heldSeq, seq+st.shift)
		}
		st.mu.Unlock()
		if holding {
			return
		}
	}

	// 多槽位：把客户端的长帧（默认 885）原地改造成 92 请求，沿用该帧自己的 seq/ts/appseq。
	if hasBody && len(body) >= frameHeaderSize+22 && multiMode {
		mc := binary.BigEndian.Uint32(body[44:48])
		if multiCmds[mc] {
			st.mu.Lock()
			cur := st.cursor
			up := st.upper
			st.mu.Unlock()
			if cur > 0 {
				key := body[55]
				n := len(body) - frameHeaderSize
				cand := fmt.Sprintf("[[1,2],[1,3],[-1],%d,%d]", cur, up)
				if len(cand) <= n {
					for len(cand) < n {
						cand += " "
					}
					newPay := make([]byte, n)
					for i := 0; i < n; i++ {
						newPay[i] = cand[i] ^ key
					}
					out := clone(pkt)
					ihl := int(out[0]&0x0f) * 4
					thl := int(out[ihl+12]>>4) * 4
					po := ihl + thl
					binary.BigEndian.PutUint32(out[po+44:po+48], 92)
					copy(out[po+frameHeaderSize:po+frameHeaderSize+n], newPay)
					fixChecksums(out)
					if sendDivert(h, out, st.sendAddr(addr)) {
						st.mu.Lock()
						st.multiSent++
						k := st.multiSent
						st.cursor = cur - 15
						st.mu.Unlock()
						fmt.Printf("[%s] 多槽位 %d -> 92：游标=%d 长度=%d（第 %d 次）\n",
							time.Now().Format("15:04:05"), mc, cur, n, k)
						return
					}
				}
			}
		}
	}

	// 实验：把客户端的 90009 签收帧改造成 92 请求插入（沿用它的 appseq/ts），
	// 目的是在没有滚动、没有客户端 92 的情况下也能持续取页。
	if hasBody && len(body) >= frameHeaderSize+6 && binary.BigEndian.Uint32(body[44:48]) == 90009 && os.Getenv("STZB_ACK_TO_92") == "1" {
		st.mu.Lock()
		tpl2 := append([]byte(nil), st.tpl...)
		if len(tpl2) == 0 && len(body) >= frameHeaderSize {
			// 用当前这条 90009 的帧头当模板（token 与会话一致，只有 cmd/请求体不同）
			tpl2 = append([]byte(nil), body[:frameHeaderSize]...)
		}
		cur2 := st.cursor
		if cur2 == 0 {
			if v, err := strconv.ParseInt(os.Getenv("STZB_FIRST_CURSOR"), 10, 64); err == nil && v > 0 {
				cur2 = v
			}
		}
		up2 := st.upper
		ihl2 := int(pkt[0]&0x0f) * 4
		thl2 := int(pkt[ihl2+12]>>4) * 4
		ip2 := append([]byte(nil), pkt[0:ihl2]...)
		tcp2 := append([]byte(nil), pkt[ihl2:ihl2+thl2]...)
		aSeq := binary.BigEndian.Uint32(body[48:52])
		aTS := binary.BigEndian.Uint32(body[52:56])
		_ = tpl2
		_ = ip2
		_ = tcp2
		// 原地改写：沿用这一帧自己的 seq/appseq/ts/长度，只把 cmd 换成 92、
		// 把请求体换成取页游标并补齐空格，字节数完全不变 → 不产生任何 seq 空洞。
		st.mu.Unlock()
		n2 := len(body) - frameHeaderSize
		cand2 := fmt.Sprintf("[[1,2],[1,3],[-1],%d,%d]", cur2, up2)
		if cur2 > 0 && n2 >= len(cand2) {
			for len(cand2) < n2 {
				cand2 += " "
			}
			key2 := body[55]
			out := clone(pkt)
			ihl2b := int(out[0]&0x0f) * 4
			thl2b := int(out[ihl2b+12]>>4) * 4
			po2 := ihl2b + thl2b
			binary.BigEndian.PutUint32(out[po2+44:po2+48], 92)
			for i := 0; i < n2; i++ {
				out[po2+frameHeaderSize+i] = cand2[i] ^ key2
			}
			fixChecksums(out)
			if sendDivert(h, out, addr) {
				st.mu.Lock()
				st.inserted++
				k2 := st.inserted
				st.cursor = cur2 - 15
				st.mu.Unlock()
				fmt.Printf("[%s] 90009->92 原地：appseq=%d ts=%d 游标=%d 长度=%d（第 %d 次）\n",
					time.Now().Format("15:04:05"), aSeq, aTS, cur2, n2, k2)
				return
			}
		}
	}

	// replace 模式：把客户端这一帧的游标换成我们算出来的值（同长度、原地改），
	// 用它自己的 TCP 序号发出去，原帧不再放行。
	if hasBody && len(body) >= frameHeaderSize+6 && binary.BigEndian.Uint32(body[44:48]) == 92 && replaceMode {
		st.mu.Lock()
		// 「收到一页才发下一发」：上一发还没回来（且未超 3 秒）就把客户端这一帧原样放行，
		// 避免客户端一直等我们的替换帧而卡住界面。
		if st.replPending && time.Since(st.replAt) < replWait {
			st.mu.Unlock()
			sendDivert(h, pkt, addr)
			return
		}
		st.replPending = true
		st.replAt = time.Now()
		// A3：客户端会把同一帧连发多次（01:11 日志 6381860 -> 6382166 连发 3 次，
		// appseq 相同）。第一帧已经改写，后面几帧再改写成同一个 target 只会被
		// 服务端去重静默，客户端一直等。这些帧原样放行，界面反而能拿到它自己那页。
		var aseqNow uint32
		if len(body) >= 52 {
			aseqNow = binary.BigEndian.Uint32(body[48:52])
		}
		if aseqNow != 0 && aseqNow == st.lastASeq && time.Since(st.lastASeqAt) < 5*time.Second {
			st.lastASeqAt = time.Now()
			st.mu.Unlock()
			sendDivert(h, pkt, addr)
			return
		}
		st.lastASeq = aseqNow
		st.lastASeqAt = time.Now()
		c0v, _, c0ok := payloadCursor(body)
		// 分片并行：首次见到客户端 92 时，按 shardGap 把历史切成 shardN 段，
		// 之后每次替换轮流打不同的段，互不重叠，产量近似线性叠加。
		// 起锚点：客户端请求带的游标最常见，但没有时就退到「已知最新 id + 1」。
		// 实测切页签时客户端经常发游标=0 的请求（增量轮询），只认 c0 会让分片永远不就绪
		// （exp17：0 次替换、48 页里 34 页是空页）。
		seedBase := int64(0)
		if c0ok && c0v > 20 {
			seedBase = c0v
		} else if st.upper > 0 {
			seedBase = st.upper + 1
		}
		if seedBase > 20 && !st.shardSeeded {
			st.shardCur = make([]int64, shardN)
			for i := 0; i < shardN; i++ {
				v := seedBase - 15 - int64(i)*shardGap
				if v < 20 {
					v = 20
				}
				st.shardCur[i] = v
			}
			st.shardSeeded = true
			fmt.Printf("[%s] 分片就绪：%d 段，起始 %d，间隔 %d（锚点来源 %s）\n",
				time.Now().Format("15:04:05"), shardN, seedBase-15, shardGap,
				map[bool]string{true: "客户端游标", false: "已知最新id"}[c0ok && c0v > 20])
		}
		// 连续模式（STZB_SHARDS=1）：只按「上一页最小 id」一页页往回推，绝不跳段。
		// 多分片模式是为「快速抽样」设计的，会漏掉分片之间的大段战报，补历史必须关掉。
		contig := shardN <= 1
		st.contig = contig
		target := int64(0)
		if st.shardSeeded && !contig {
			i := st.fireN % shardN
			st.fireN++
			st.lastShard = i
			target = st.shardCur[i]
			if target > 20 {
				st.shardCur[i] = target - replStep
				if st.shardCur[i] < 20 {
					st.shardCur[i] = 20
				}
			}
		}
		// 锚点优先：实测人工滑动时客户端的 92 游标就是"上一页最小 id - 1"，一页 15 条、
		// 跨度 120~250（id 稀疏）。所以替换目标必须用这个锚点 chainCur，而不是盲目 -15：
		// 盲目 -15 会落在同一页窗口里回同一页；再往下就掉出服务端认的锚点，回空页。
		if st.chainCur == 0 && contig && c0ok && c0v > 20 {
			// 连续模式：直接从客户端这次请求的游标起步，一页页往回走。
			st.chainCur = c0v
		}
		if st.chainCur == 0 {
			// 起始锚点：一个已知能翻到历史的游标（实测 5762639 起有效），只种一次，
			// 之后每页都用回包里的最小 id 往前推进，不能钉死（钉死会一直回同一页）。
			if fix := os.Getenv("STZB_CURSOR_FIX"); fix != "" {
				if v, err := strconv.ParseInt(fix, 10, 64); err == nil && v > 0 {
					st.chainCur = v
					fmt.Printf("[%s] 游标锚点 = %d\n", time.Now().Format("15:04:05"), v)
				}
			}
		}
		if st.chainCur > 0 {
			// 注意：锚点刚种下时 lastReply 是零值，不能拿它算"超时"，否则一上来就先跳 -220，
			// 跳出服务端认的锚点窗口，后面的请求全部回空页（exp31 就是这么废掉的）。
			if !contig && !st.lastReply.IsZero() && time.Since(st.lastReply) > 3*time.Second {
				// 3 秒没回包：按实测页宽估算往后跳，避免整条链卡死在一页上。
				st.chainCur -= 220
				if st.chainCur < 20 {
					st.chainCur = 20
				}
			}
			target = st.chainCur
		}
		// A1：同一个 (target, upper) 再问一次，服务端只会静默丢弃。已经问过就
		// 主动往下挪一页，换一个没问过的窗口，别把这一帧白白浪费掉。
		if target > 0 && st.lastAsk > 0 && target == st.lastAsk &&
			st.upper == st.lastAskUpper && time.Since(st.lastAskAt) < 15*time.Second {
			step := st.lastSpan
			if step < 15 {
				step = 15
			}
			target -= step
			if target < 20 {
				target = 20
			}
			st.chainCur = target
			fmt.Printf("[%s] 目标重复，自动下移 %d -> %d\n",
				time.Now().Format("15:04:05"), st.lastAsk, target)
		}
		st.mu.Unlock()
		if target > 0 {
			if c0, _, ok0 := payloadCursor(body); ok0 {
				var aseq uint32
				if len(body) >= 52 {
					aseq = binary.BigEndian.Uint32(body[48:52])
				}
				fmt.Printf("[%s] 见到客户端 92：游标=%d 目标=%d appseq=%d\n", time.Now().Format("15:04:05"), c0, target, aseq)
			}
			if c0, _, ok := payloadCursor(body); ok {
				key := body[55]
				n := len(body) - frameHeaderSize
				old := make([]byte, n)
				for i := 0; i < n; i++ {
					old[i] = body[frameHeaderSize+i] ^ key
				}
				// 通用改写：在明文里定位「游标」那个十进制数，用同样位数的目标值替换，
				// 其余字节原样保留。个人/同盟两种列表的请求体结构并不一样（长度可能差一截），
				// 硬套固定格式会「长度不符」失败——exp15 里 74 次替换有 60 次就是这样丢的。
				cand, okr := rewriteCursor(string(old), c0, target)
				// 请求体最后那个数是「已知最新 id」(upper)。实测客户端平时发的是 0，
				// 而服务端只有在 upper = 当前最新 id 时才肯往回翻历史页——只改游标会让它
				// 当成"增量轮询"，回空页或 5028。所以两个数一起改。
				if okr && st.upper > 0 {
					if c2, ok2 := rewriteLastNumber(cand, st.upper); ok2 {
						cand = c2
					}
				}
				if okr && len(cand) == n {
					newPay := make([]byte, n)
					for i := 0; i < n; i++ {
						newPay[i] = cand[i] ^ key
					}
					out := clone(pkt)
					ihl := int(out[0]&0x0f) * 4
					thl := int(out[ihl+12]>>4) * 4
					po := ihl + thl
					copy(out[po+frameHeaderSize:po+frameHeaderSize+n], newPay)
					fixChecksums(out)
					sendDivert(h, out, st.sendAddr(addr))
					st.mu.Lock()
					st.replaced++
					replaced := st.replaced
					st.lastAsk = target
					st.lastAskUpper = st.upper
					st.lastAskAt = time.Now()
					st.mu.Unlock()
					fmt.Printf("[%s] 替换 92：客户端游标 %d -> %d（第 %d 次）\n",
						time.Now().Format("15:04:05"), cursorOf(old), target, replaced)
					return
				}
				if os.Getenv("STZB_PAD") == "1" {
					// 个人页签的 92 请求体只有 22 字节、游标恒为 0（拿不到历史页），
					// 直接把它补成同盟那种 28 字节请求体、塞进锚点游标：
					// TCP 上多发 6 字节，靠 st.shift 平移后续客户端帧（和插入帧同一套机制）。
					np := fmt.Sprintf(payloadF, target, 0)
					if len(np) != n {
						frame := make([]byte, frameHeaderSize+len(np))
						copy(frame, body[:frameHeaderSize])
						binary.BigEndian.PutUint32(frame[0:4], uint32(len(frame)-4))
						binary.BigEndian.PutUint32(frame[44:48], 92)
						for i := 0; i < len(np); i++ {
							frame[frameHeaderSize+i] = np[i] ^ key
						}
						ihl2 := int(pkt[0]&0x0f) * 4
						thl2 := int(pkt[ihl2+12]>>4) * 4
						np2 := wrapFrame(clone(pkt[:ihl2]), clone(pkt[ihl2:ihl2+thl2]), frame, seq, ack)
						if np2 != nil && sendDivert(h, np2, st.sendAddr(addr)) {
							st.mu.Lock()
							st.shift += uint32(len(frame)) - uint32(n)
							st.replaced++
							st.mu.Unlock()
							fmt.Printf("[%s] [PAD] 个人请求补成同盟请求：游标 -> %d（+%d 字节）\n",
								time.Now().Format("15:04:05"), target, len(frame)-n-frameHeaderSize)
							return
						}
					}
				}
				fmt.Printf("[%s] 替换失败：长度不符 old=%d new=%d\n", time.Now().Format("15:04:05"), n, len(cand))
			}
		}
	}

	// 客户端帧放行（seq 平移）
	if shift > 0 {
		out := clone(pkt)
		ihl := int(out[0]&0x0f) * 4
		binary.BigEndian.PutUint32(out[ihl+4:ihl+8], seq+shift)
		// 应用层序号统一由我们分配：客户端帧与注入帧共用同一个递增计数器，
		// 否则注入帧会和客户端帧撞同一个 appseq，服务端按重放丢弃。
		if hasBody && len(body) >= 52 {
			st.mu.Lock()
			if st.appSeq == 0 {
				st.appSeq = binary.BigEndian.Uint32(body[48:52])
			}
			st.appSeq++
			as := st.appSeq
			st.mu.Unlock()
			thl := int(out[ihl+12]>>4) * 4
			if off := ihl + thl; len(out) >= off+52 {
				binary.BigEndian.PutUint32(out[off+48:off+52], as)
			}
		}
		fixChecksums(out)
		sendDivert(h, out, st.sendAddr(addr))
	} else {
		sendDivert(h, pkt, st.sendAddr(addr))
	}

	if hasBody && len(body) >= frameHeaderSize && binary.BigEndian.Uint32(body[44:48]) == 90009 {
		st.mu.Lock()
		if st.ackHdr == nil {
			st.ackHdr = append([]byte(nil), body[:frameHeaderSize]...)
			st.tsAck = binary.BigEndian.Uint32(body[52:56])
		}
		st.mu.Unlock()
	}

	if seedBody != nil {
		st.mu.Lock()
		ihl := int(pkt[0]&0x0f) * 4
		st.ipHdr = append([]byte(nil), pkt[:ihl]...)
		st.tcpHdr = append([]byte(nil), pkt[ihl:ihl+20]...)
		st.tpl = seedBody
		st.lastTS = binary.BigEndian.Uint32(seedBody[52:56])
		st.appSeq = binary.BigEndian.Uint32(seedBody[48:52])
		if c, up, ok := payloadCursor(seedBody); ok {
			st.cursor = c
			seedCursor = c
			if up > 0 {
				st.upper = up
			}
		} else {
			os.WriteFile(`C:\Users\User\Desktop\moneyyyy\wd\seed.bin`, seedBody, 0644)
			fmt.Printf("模板解析失败，已存 wd\\seed.bin：%x\n", seedBody)
		}
		cur := st.cursor
		st.mu.Unlock()
		fmt.Printf("[%s] 模板就绪：游标=%d ts=%d seq=%d 帧长=%d\n",
			time.Now().Format("15:04:05"), cur, binary.BigEndian.Uint32(seedBody[52:56]),
			binary.BigEndian.Uint32(seedBody[48:52]), len(seedBody))
	}

	if !replaceMode && !listenOnly {
		sendNext(h, addr, st)
	}
}

func handleInbound(h uintptr, pkt, addr []byte, st *state) {
	body, hasBody := tcpPayload(pkt)

	if hasBody && len(body) > 0 {
		st.mu.Lock()
		// 研测：把所有非 92 的入向帧也落盘（STZB_DUMP_ALL=<file>）。
		// 竞品的库里有「电视播报」表，说明它解析了 92 以外的命令；
		// 这里先把原始帧攒下来，明早离线判断还有没有别的通道在带战报。
		if dumpAll := os.Getenv("STZB_DUMP_ALL"); dumpAll != "" {
			st.allBuf = append(st.allBuf, body...)
			for len(st.allBuf) >= 4 {
				total := int(binary.BigEndian.Uint32(st.allBuf[0:4])) + 4
				if total <= frameHeaderSize || total > 1<<21 {
					st.allBuf = st.allBuf[1:]
					continue
				}
				if len(st.allBuf) < total {
					break
				}
				frame := st.allBuf[:total]
				if c := binary.BigEndian.Uint32(frame[4:8]); c != 92 {
					payload := frame[16:]
					if len(payload) > 262144 {
						payload = payload[:262144]
					}
					if f, ferr := os.OpenFile(dumpAll, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); ferr == nil {
						fmt.Fprintf(f, "cmd=%d len=%d hex=% x\n", c, total, payload)
						f.Close()
					}
				}
				st.allBuf = st.allBuf[total:]
			}
			if len(st.allBuf) > 1<<22 {
				st.allBuf = st.allBuf[len(st.allBuf)-(1<<20):]
			}
		}
		if os.Getenv("STZB_DBG") == "1" && len(body) >= 18 {
			if c := binary.BigEndian.Uint32(body[4:8]); c != 92 {
				tail := body[17:]
				if len(tail) > 24 {
					tail = tail[:24]
				}
				fmt.Printf("[%s] 入向 cmd=%d len=%d msg=%d hex=% x\n",
					time.Now().Format("15:04:05"), c,
					binary.BigEndian.Uint32(body[0:4])+4,
					binary.BigEndian.Uint32(body[8:12]), tail)
			}
		}
		inSeq, _ := tcpSeq(pkt)
		st.collect(inSeq, body)
		done, page, msgID := st.takePage()
		if done {
			st.pages++
			st.lastReply = time.Now()
			if maxID := maxAiid(page); maxID > 0 && st.upper == 0 {
				st.upper = maxID
			}
			if replaceMode {
				st.replPending = false
			}
			// 每页都打出行 id 区间与条数：验收指标必须是去重后的 battle_id 数，
			// 只数"页数"会被重复页灌水（exp14 就是这样虚高的）。
			fmt.Printf("[%s] 页%d: n=%d min=%d max=%d\n", time.Now().Format("15:04:05"),
				st.pages, countAiid(page), minAiid(page), maxAiid(page))
			if cut := os.Getenv("STZB_STOP_BEFORE"); cut != "" {
				if v, e := strconv.ParseInt(cut, 10, 64); e == nil && v > 0 {
					if mt := maxTime(page); mt > 0 && mt < v {
						// 第一页就比截止还旧，说明游戏列表停在很久以前（用户上次滑到深处）。
						// 只跳一次最新页重新开始，避免「拿一页旧数据→退出→被拉起」的死循环。
						if !st.jumpedTop {
							st.jumpedTop = true
							st.cursor = 9999999
							st.chainCur = 9999999
							fmt.Printf("[%s] 起始位置(%s)比截止(%s)还旧，先跳到最新页重来\n",
								time.Now().Format("15:04:05"),
								time.Unix(mt, 0).Format("01-02 15:04"), time.Unix(v, 0).Format("01-02 15:04"))
							st.mu.Unlock()
							return
						}
						fmt.Printf("[%s] 已翻到 %s，早于目标 %s，任务完成，退出\n",
							time.Now().Format("15:04:05"),
							time.Unix(mt, 0).Format("01-02 15:04"), time.Unix(v, 0).Format("01-02 15:04"))
						os.Exit(0)
					}
				}
			}
			if minID := minAiid(page); minID > 0 {
				if st.prevMin > 0 && st.prevMin-minID > 400 {
					fmt.Printf("[%s] 警告：游标跳跃 %d 个 id（上一页 min=%d 本页 min=%d），可能漏抓\n",
						time.Now().Format("15:04:05"), st.prevMin-minID, st.prevMin, minID)
				}
				st.prevMin = minID
				// cursor 是「开区间上界」：客户端请求里 C = 上一页最大 id + 1，
				// 服务端返回 id < C 的 15 条。所以下一页游标就是本页最小 id 本身。
				st.cursor = minID
				if mx := maxAiid(page); mx > minID {
					st.lastSpan = mx - minID
				}
				if serialMode {
					st.needSend = true
					st.pendingAt = time.Time{}
				}
				if replaceMode || os.Getenv("STZB_INS_PATCH") == "1" {
					// 实测约定：请求 C 返回 id < C，下一页游标就是本页最小 id 本身。
					// 只允许单调往下走：客户端自己请求的最新页（比锚点新）不能把锚点顶回去，
					// 否则整条链会一直停在最新段，改写出来的请求全被服务端判成"已发过"而回空页。
					if len(st.pendCurs) > 0 {
						req := st.pendCurs[0]
						st.pendCurs = st.pendCurs[1:]
						if minID > 1 {
							for i, l := range st.lanes {
								if l == req {
									st.lanes[i] = minID
									break
								}
							}
						}
					}
					if minID > 1 && (st.chainCur == 0 || minID < st.chainCur) {
						st.chainCur = minID
					}
				}
			} else if st.cursor > 200 {
				step := st.lastSpan
				if step < 74 {
					step = 74
				}
				st.cursor -= step
				// 空页 = 这个窗口服务端已经没有新内容（或本连接已发过）。replace 模式下
				// 改写目标必须跟着往下走，否则每个客户端 92 都被改回同一个已消费游标，
				// 服务端一直回空页、客户端不停重发，形成死循环
				// （11-23 00:41 实测：client 游标 6433978 一直改写成 6434910，7 次/秒空页）。
				if replaceMode && (st.chainCur == 0 || st.chainCur > st.cursor) {
					st.chainCur = st.cursor
				}
			}
			// 空页（服务端没给任何 battle_id）：说明这一段的 id 已经被这条连接发过，
			// 让刚才开火的那个分片直接大退，避免一直在同一片空区打转。
			if minAiid(page) <= 0 && !st.contig && st.shardSeeded && st.lastShard >= 0 && st.lastShard < len(st.shardCur) {
				nv := st.shardCur[st.lastShard] - shardGap*3
				if nv < 20 {
					nv = 20
				}
				st.shardCur[st.lastShard] = nv
			}
			pages, cur := st.pages, st.cursor
			if st.outN > 0 {
				st.outN--
			}
			st.mu.Unlock()
			fmt.Printf("[%s] 第 %d 页：解压 %d 字节，msgID=%d，下一页游标 %d\n",
				time.Now().Format("15:04:05"), pages, len(page), msgID, cur)
			if dumpPath := os.Getenv("STZB_DUMP"); dumpPath != "" && len(page) > 0 {
				if f, ferr := os.OpenFile(dumpPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); ferr == nil {
					fmt.Fprintf(f, "92 %s\n", hex.EncodeToString(page))
					f.Close()
				}
			}
			// replace 模式下默认不插帧（插帧容易推乱 TCP 字节流）；
			// 但开启 STZB_INS_PATCH 时，每收到一页就用并行游标再发一帧，
			// 这样不等客户端滚动也能持续往后翻（吞吐按 STZB_PARA 放大）。
			if replaceMode {
				_ = msgID
				if os.Getenv("STZB_INS_PATCH") == "1" {
					go sendNext(h, addr, st)
				}
			} else if !listenOnly {
				// 按竞品节奏发：回包 → 400ms → 90009 签收 → 400ms → 下一个 92
				go func(mid uint32) {
					time.Sleep(time.Duration(envMs("STZB_ACK_MS", 200)) * time.Millisecond)
					sendAck(h, addr, st, mid)
					time.Sleep(time.Duration(envMs("STZB_NEXT_MS", 120)) * time.Millisecond)
					sendNext(h, addr, st)
				}(msgID)
			}
		} else {
			st.mu.Unlock()
		}
	}

	// ack 反向平移
	st.mu.Lock()
	shift, base, hasBase := st.shift, st.base, st.hasBase
	st.mu.Unlock()
	ack, ok := tcpAck(pkt)
	if ok && shift > 0 && hasBase && ack >= base+shift {
		out := clone(pkt)
		ihl := int(out[0]&0x0f) * 4
		binary.BigEndian.PutUint32(out[ihl+8:ihl+12], ack-shift)
		fixChecksums(out)
		sendDivertIn(h, out, st.sendAddr(addr))
		return
	}
	sendDivertIn(h, pkt, st.sendAddr(addr))
}

// sendNext 组一帧 92 插到客户端字节流末尾（客户端后续帧会被平移）。
var digitRe = regexp.MustCompile(`\d+`)

var shardN = func() int {
	n := envMs("STZB_SHARDS", 5)
	if n < 1 {
		n = 1
	}
	if n > 8 {
		n = 8
	}
	return int(n)
}()

var shardGap = func() int64 {
	n := envMs("STZB_SHARD_GAP", 2500)
	if n < 100 {
		n = 100
	}
	return int64(n)
}()

// replWait：上一发替换还没回包时，客户端后续 92 原样放行的等待时间。
// 3 秒太长——切页签每 1~1.5 秒就一次请求，等 3 秒意味着大部分请求被放行成重复页。
var replWait = func() time.Duration {
	n := envMs("STZB_REPL_WAIT", 0)
	return time.Duration(n) * time.Millisecond
}()

var replStep = func() int64 {
	n := envMs("STZB_REPL_STEP", 15)
	if n < 15 {
		n = 15
	}
	return int64(n)
}()

func envMs(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func sendNext(h uintptr, addr []byte, st *state) {
	st.mu.Lock()
	if os.Getenv("STZB_DBG") == "1" {
		fmt.Printf("[FIRE-TICK] liveHdr=%v outIP=%v cliAppSeq=%d cursor=%d\n", st.liveHdr != nil, st.outIP != nil, st.cliAppSeq, st.cursor)
	}
	if st.liveHdr != nil {
		// 帧头用客户端实时帧（本会话 token），不要去用可能过期的预存模板。
		st.tpl = append([]byte(nil), st.liveHdr...)
	}
	if st.tpl == nil && presetSeed != nil {
		st.tpl = append([]byte(nil), presetSeed...)
	}
	ready := st.outIP != nil && st.tpl != nil
	st.mu.Unlock()
	if !ready {
		return // 还没见过客户端出向包，方向头不可用，先不发
	}
	if os.Getenv("STZB_PASSIVE") != "" {
		return
	}
	if os.Getenv("STZB_INS_PATCH") == "1" {
		// 改写重放：拿到客户端真帧后，每隔 1.2 秒塞一帧（游标 = 锚点链当前值），
		// 等回包把链往前推，再发下一帧。
		st.mu.Lock()
		if st.chainCur == 0 {
			if fix := os.Getenv("STZB_CURSOR_FIX"); fix != "" {
				if v, err := strconv.ParseInt(fix, 10, 64); err == nil && v > 0 {
					st.chainCur = v
					fmt.Printf("[PATCH] 锚点 = %d\n", v)
				}
			}
		}
		// 注入节拍：STZB_PATCH_MS 控制串行节拍；STZB_PARA>1 时改为「最多 N 帧在途」，
		// 每帧用一条独立游标（lanes），回包各自推进，吞吐按并行度放大。
		paraN := envMs("STZB_PARA", 1)
		st.paraN = paraN
		var okPatch bool
		if paraN > 1 {
			okPatch = len(st.cli92) >= frameHeaderSize && st.chainCur > 0 &&
				len(st.pendCurs) < paraN && time.Since(st.lastSent) > 60*time.Millisecond
		} else {
			okPatch = len(st.cli92) >= frameHeaderSize && st.chainCur > 0 &&
				time.Since(st.pendingAt) > time.Duration(envMs("STZB_PATCH_MS", 1200))*time.Millisecond
		}
		st.mu.Unlock()
		if !okPatch {
			return
		}
	} else if os.Getenv("STZB_INS_RAW") == "1" {
		// 原样重放模式：只发一次，而且必须先抓到客户端自己的一帧 92。
		st.mu.Lock()
		rawOK := len(st.cli92) >= frameHeaderSize && !st.rawSent
		st.mu.Unlock()
		if !rawOK {
			return
		}
	}
	st.mu.Lock()
	if st.tpl == nil || st.ipHdr == nil {
		st.mu.Unlock()
		return
	}
	if serialMode {
		// 串行模式：一次只发一帧，等上一帧的回包（游标 = 本页最小 id）再发下一帧。
		if !st.needSend {
			st.mu.Unlock()
			return
		}
		st.needSend = false
		st.pendingAt = time.Now()
	} else if fireMode == 0 && st.outN >= st.maxOut {
		st.mu.Unlock()
		return
	}
	if !st.hasBase {
		st.base = st.clientEnd
		st.hasBase = true
	}
	insertSeq := st.clientEnd + st.shift
	// 应用层 seq/ts 必须接着客户端实时值走（模板里的旧值会让服务端把连接踢掉）。
	if st.cliAppSeq != 0 && !st.seqSeeded {
		st.appSeq = st.cliAppSeq
		st.seqSeeded = true
	}
	if st.cliTS != 0 && !st.tsSeeded {
		st.lastTS = st.cliTS
		st.tsSeeded = true
	}
	if st.tsDelta == 0 {
		st.tsDelta = 1
	}
	ts := uint32(int64(st.lastTS) + int64(st.tsDelta))
	if os.Getenv("STZB_INS_TS") == "copy" {
		ts = st.lastTS
	}
	st.lastTS = ts
	st.appSeq++
	appSeq := st.appSeq
	if patchMode && st.cliAppSeq != 0 {
		// 客户端 appseq 每帧 +2（实测 003aaee8→ea→ec），所以偶数号归客户端。
		// 我们占用两个偶数之间的奇数号：cliAppSeq + appShift + 1，然后把 appShift 推进 2，
		// 客户端后续帧整体 +appShift 后仍然落在偶数上，两边永不相撞。
		appSeq = st.cliAppSeq + st.appShift + 1
	}
	ack := st.clientAck
	cursor := st.cursor
	if zeroMode {
		if cursor == 0 {
			cursor = 0
		}
	} else if stepMode {
		// 客户端自己翻页时每次只退 74（抓包实测 4750395 -> 4750321），按理服务端认这个节奏。
		cursor = seedCursor - int64(74*sentCount)
		sentCount++
	}
	upper := st.upper
	tpl := append([]byte(nil), st.tpl...)
	ip := append([]byte(nil), st.ipHdr...)
	tcp := append([]byte(nil), st.tcpHdr...)
	if st.outIP != nil && st.outTCP != nil {
		ip = append([]byte(nil), st.outIP...)
		tcp = append([]byte(nil), st.outTCP...)
	}
	st.outN++
	st.inserted++
	st.mu.Unlock()

	frame := buildFrame(tpl, appSeq, ts, cursor, upper)
	if os.Getenv("STZB_INS_PATCH") == "1" || os.Getenv("STZB_INS_RAW") == "1" {
		// 原样重放：把客户端自己那一帧 92 一字节不改地发出去（不改 cmd/appseq/ts/载荷），
		// 用来判定服务端到底是「认载荷里的游标」还是「认会话/appseq 配对」。
		st.mu.Lock()
		raw := st.cli92
		st.mu.Unlock()
		if len(raw) >= frameHeaderSize {
			frame = append([]byte(nil), raw...)
			if os.Getenv("STZB_INS_PATCH") == "1" {
				st.mu.Lock()
				tgt := st.chainCur
				if paraN := st.paraN; paraN > 1 {
					gap := int64(envMs("STZB_PARA_GAP", 200))
					if len(st.lanes) == 0 {
						for i := 0; i < paraN; i++ {
							st.lanes = append(st.lanes, st.chainCur-gap*int64(i))
						}
					}
					// 取「最靠新、且不在途」的那条游标来发
					best, bestVal := -1, int64(-1)
					for i, l := range st.lanes {
						if l <= 20 {
							continue
						}
						inFlight := false
						for _, c := range st.pendCurs {
							if c == l {
								inFlight = true
								break
							}
						}
						if inFlight {
							continue
						}
						if l > bestVal {
							best, bestVal = i, l
						}
					}
					if best < 0 {
						st.mu.Unlock()
						return
					}
					tgt = st.lanes[best]
					st.pendCurs = append(st.pendCurs, tgt)
				}
				st.mu.Unlock()
				if os.Getenv("STZB_MIMIC") == "1" && st.cliAppSeq != 0 {
					// 实测客户端每帧 appseq +2、ts +22~30（帧头无隐藏校验，全部字段已解释清楚）。
					// 模仿客户端连续轮询：第 n 帧用 cliAppSeq+2n / cliTS+22n。
					appSeq = st.cliAppSeq + 2*uint32(st.inserted)
					ts = st.cliTS + 22*uint32(st.inserted)
				}
				if tgt > 0 && patchFrameCursor(frame, tgt) {
					// 关键：每次重放都必须换新的 appseq/ts，否则服务端按 appseq 去重，
					// 只会回答第一帧（实测 26 次重放只有 1 页）。ts 的低字节又是载荷异或键，
					// 所以改完 ts 必须用新键把整段载荷重新异或一遍。
					oldKey := frame[frameHeaderSize-2]
					binary.BigEndian.PutUint32(frame[48:52], appSeq)
					binary.BigEndian.PutUint32(frame[52:56], ts)
					newKey := byte(ts)
					if oldKey != newKey {
						for i := frameHeaderSize; i < len(frame); i++ {
							frame[i] = (frame[i] ^ oldKey) ^ newKey
						}
					}
					fmt.Printf("[PATCH] 重放：游标 %d appseq %d ts %d（%d 字节）\n", tgt, appSeq, ts, len(frame))
				} else {
					oldKey := frame[frameHeaderSize-2]
					binary.BigEndian.PutUint32(frame[48:52], appSeq)
					binary.BigEndian.PutUint32(frame[52:56], ts)
					newKey := byte(ts)
					if oldKey != newKey {
						for i := frameHeaderSize; i < len(frame); i++ {
							frame[i] = (frame[i] ^ oldKey) ^ newKey
						}
					}
					fmt.Printf("[PATCH] 游标改不动，只换 appseq %d ts %d\n", appSeq, ts)
				}
			} else {
				fmt.Printf("[RAW] 原样重放客户端 92：%d 字节\n", len(frame))
			}
		}
	}
	pkt := wrapFrame(ip, tcp, frame, insertSeq, ack)
	st.mu.Lock()
	if holdMs := envMs("STZB_HOLD_MS", 300); holdMs > 0 {
		st.holdUntil = time.Now().Add(time.Duration(holdMs) * time.Millisecond)
	}
	st.mu.Unlock()
	if pkt == nil || !sendDivert(h, pkt, st.sendAddr(addr)) {
		st.mu.Lock()
		if st.outN > 0 {
			st.outN--
		}
		st.inserted--
		st.mu.Unlock()
		return
	}
	rememberInjected(frame)
	st.mu.Lock()
	if os.Getenv("STZB_INS_RAW") == "1" {
		st.rawSent = true
	}
	if os.Getenv("STZB_INS_PATCH") == "1" {
		st.pendingAt = time.Now()
		st.appShift += 2
	}
	st.shift += uint32(len(frame))
	st.lastSent = time.Now()
	if fireMode > 0 && fireStep > 0 {
		st.cursor -= fireStep
	}
	st.mu.Unlock()

	// 重传补偿：竞品实测对同一发重发 2~3 次（同 TCP seq、同请求体），
	// 服务端首次常丢、靠重复送达。这里补 +150ms / +350ms 两发。
	if os.Getenv("STZB_RETX") != "0" {
		dup := append([]byte(nil), pkt...)
		go func() {
			for _, d := range []time.Duration{150 * time.Millisecond, 350 * time.Millisecond} {
				time.Sleep(d)
				sendDivert(h, dup, st.sendAddr(addr))
			}
		}()
	}
}

// watchdog 处理「发出去但一直没回包」：换一个更旧的游标重试，避免链条卡死。
func watchdog(h uintptr, addr []byte, st *state) {
	st.mu.Lock()
	stuck := st.outN > 0 && !st.lastSent.IsZero() && time.Since(st.lastSent) > 1200*time.Millisecond
	if stuck {
		st.outN--
		if st.outN < 0 {
			st.outN = 0
		}
		st.retries++
		if st.retries > 3 {
			st.retries = 0
			if st.cursor > 400 {
				st.cursor -= replStep
				if st.cursor < 20 {
					st.cursor = 20
				}
			}
		}
		cur := st.cursor
		fmt.Printf("[%s] 2.5 秒没回包，重发游标 %d（第 %d 次）\n", time.Now().Format("15:04:05"), cur, st.retries)
	}
	st.mu.Unlock()
	if stuck {
		sendNext(h, addr, st)
	}
}

// sendAck 发 cmd=90009 签收上一页（请求体 = 回包消息 id 的十进制），服务端
// 认为这一页已被签收后才会回答下一页 —— 竞品 92 → 90009 → 92 的节奏即此。
func sendAck(h uintptr, addr []byte, st *state, msgID uint32) {
	st.mu.Lock()
	if st.ipHdr == nil || st.tcpHdr == nil || msgID == 0 {
		st.mu.Unlock()
		return
	}
	hdr := st.ackHdr
	if hdr == nil {
		if st.tpl == nil {
			st.mu.Unlock()
			return
		}
		hdr = append([]byte(nil), st.tpl[:frameHeaderSize]...)
		binary.BigEndian.PutUint32(hdr[44:48], 90009)
	}
	if st.tsAck == 0 {
		st.tsAck = 15921337
	}
	st.tsAck++
	ts := st.tsAck
	dupMode := os.Getenv("STZB_INS_APPSEQ") == "dup"
	if !dupMode {
		st.appSeq++
	}
	appSeq := st.appSeq
	insertSeq := st.clientEnd + st.shift
	ack := st.clientAck
	ip := append([]byte(nil), st.ipHdr...)
	tcp := append([]byte(nil), st.tcpHdr...)
	if st.outIP != nil && st.outTCP != nil {
		ip = append([]byte(nil), st.outIP...)
		tcp = append([]byte(nil), st.outTCP...)
	}
	st.mu.Unlock()

	frame := buildFrameRaw(hdr, appSeq, ts, strconv.FormatUint(uint64(msgID), 10))
	pkt := wrapFrame(ip, tcp, frame, insertSeq, ack)
	if pkt == nil || !sendDivert(h, pkt, st.sendAddr(addr)) {
		return
	}
	st.mu.Lock()
	st.shift += uint32(len(frame))
	st.mu.Unlock()
}

// ============================================================================
// comp 模式：忠实复刻竞品抓包实测的取页链路（HANDOFF 2026-11-26 竞品机制）。
//   核心三件事（抓包证明的差异点）：
//   1) 全局 appseq 连续 +1：出向每一帧（客户端自己的帧 + 我们插的帧）都改写成
//      下一个连续号，服务端看到的序列严格单调——这是竞品成功、我们旧版失败的关键。
//   2) 严格单帧在途：插一帧 → 等回包 → 等客户端对这页发 90009 签收 → 才插下一帧。
//   3) 首帧游标=0 取最新页，之后游标 = 上一页最小 battle_id。
//   TCP：上行客户端帧 seq += 已插字节；下行服务端 ack -= 已插字节（沿用旧版做法）。
// ============================================================================

var compDbg = os.Getenv("STZB_COMP_DBG") == "1"

// compTrace：诊断用,把锁定连接上每个包的 seq/ack/len/flags 逐行落盘,
// 用来逐包追"插帧后 TCP 字节账在哪一步漂移、服务端 ack 在哪停、何时 RST/FIN"。
func compTrace(line string) {
	if !compDbg {
		return
	}
	path := os.Getenv("STZB_COMP_TRACE")
	if path == "" {
		path = `C:\Users\User\Desktop\moneyyyy\wd\comp_trace.txt`
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), line)
		f.Close()
	}
}

func tcpFlagsStr(pkt []byte) string {
	if len(pkt) < 40 {
		return ""
	}
	ihl := int(pkt[0]&0x0f) * 4
	if len(pkt) < ihl+14 {
		return ""
	}
	fl := pkt[ihl+13]
	s := ""
	for i, c := range []byte("FSRPAU") {
		if fl&(1<<uint(i)) != 0 {
			s += string(c)
		}
	}
	return s
}

func compOutbound(h uintptr, pkt, addr []byte, st *state) {
	if len(pkt) < 40 || pkt[0]>>4 != 4 {
		sendDivert(h, pkt, st.sendAddr(addr))
		return
	}
	ihl := int(pkt[0]&0x0f) * 4
	if len(pkt) < ihl+20 {
		sendDivert(h, pkt, st.sendAddr(addr))
		return
	}
	tcp := pkt[ihl:]
	sport := binary.BigEndian.Uint16(tcp[0:2])
	seq := binary.BigEndian.Uint32(tcp[4:8])
	ack := binary.BigEndian.Uint32(tcp[8:12])
	body, hasBody := tcpPayload(pkt)
	plen := 0
	if hasBody {
		plen = len(body)
	}
	magic := hasBody && plen >= frameHeaderSize && binary.BigEndian.Uint32(body[4:8]) == 0x0000B056
	tcpFlags := byte(0)
	if len(tcp) >= 14 {
		tcpFlags = tcp[13]
	}
	isFin := tcpFlags&0x01 != 0
	isRst := tcpFlags&0x04 != 0
	takeover := os.Getenv("STZB_TAKEOVER") == "1" && !compShadow

	// 接管(STZB_TAKEOVER=1):客户端在锁定的报表连接上发 FIN/RST 要关连接时 →
	// 吞掉不转发给服务端,把这条连接接管成影子连接。服务端收不到 FIN、连接保持 Established,
	// 我方靠心跳续命 + 独占注入,在这一条连接上全速自驱(复刻竞品"一条连接用到底")。
	// 客户端已退场,之后这条连接上再无客户端帧,appseq 纯我方序列、无并发倒挂。
	if takeover && (isFin || isRst) {
		st.mu.Lock()
		// 只接管"已经在产出数据"的连接(cursor>0 = 至少解出过一页)。没产出就接管
		// 等于攥着一条没报表流的死连接,自驱循环(靠解页触发注入)永远起不来。
		onThis := st.outKey != 0 && sport == st.outKey && st.compReady && st.cursor > 0
		wasTaken := st.taken
		if onThis {
			st.taken = true
		}
		st.mu.Unlock()
		if onThis {
			if compDbg && !wasTaken {
				compTrace(fmt.Sprintf("TAKEOVER 接管连接 sport=%d(吞客户端 %s,转影子自驱)", sport, tcpFlagsStr(pkt)))
			}
			return // 吞掉:不转发给服务端,连接归我方
		}
	}

	// UI 活动帧复刻:捕获客户端的 885/7041/694/90006 当模板(存最新一帧),供锁定后补发保活。
	if os.Getenv("STZB_UIKEEP") == "1" && magic {
		c := binary.BigEndian.Uint32(body[44:48])
		if c == 885 || c == 7041 || c == 694 || c == 90006 {
			total := int(binary.BigEndian.Uint32(body[0:4])) + 4
			if total >= frameHeaderSize && total <= len(body) {
				st.mu.Lock()
				if st.uiTpl == nil {
					st.uiTpl = map[uint32][]byte{}
				}
				st.uiTpl[c] = append([]byte(nil), body[:total]...)
				st.mu.Unlock()
			}
		}
	}

	st.mu.Lock()
	var trigNext, trigFirst bool
	var outAppSeq uint32 // 埋点:本客户端帧改写后的 appseq(查 appseq 与字节位置是否倒挂)
	// 游戏同时开多条到 8001 的连接，每条 seq/ack 各自独立。关键教训（抓包实锤）：
	// 只能锁定「客户端发报请求 cmd=92 的那条连接」，而且用【这条连接自己的 ack/seq】。
	// 用别条连接的 ack 发过去，服务端一看 ack 不对就 RST，连环重连 → 0 回包。
	locked := st.outKey != 0 && sport == st.outKey
	onLocked := false
	if magic {
		cmd := binary.BigEndian.Uint32(body[44:48])
		aseq := binary.BigEndian.Uint32(body[48:52])
		ts := binary.BigEndian.Uint32(body[52:56])
		switch {
		case cmd == 92 && sport != st.outKey && st.taken:
			// 接管态:已独占一条影子连接,新连接的 92 不接管,原样放行(让游戏自己那条连接正常跑)。
		case cmd == 92 && sport != st.outKey:
			// （重新）锁定到这条发报请求的连接，全部状态按这条连接重置。
			st.outKey = sport
			st.outAddr = append(st.outAddr[:0], addr...)
			st.outIP = append(st.outIP[:0], pkt[:ihl]...)
			st.outTCP = append(st.outTCP[:0], tcp[:20]...)
			st.ipHdr = st.outIP
			st.tcpHdr = st.outTCP
			st.liveHdr = append(st.liveHdr[:0], body[:frameHeaderSize]...)
			st.clientAck = ack            // 这条连接自己的 ack（修复点）
			st.clientEnd = seq + uint32(plen)
			st.compLockSeq = seq + uint32(plen) // 锁定前沿:之前的老段重传时保留原始 appseq(§17 修复)
			st.taken = false               // 新连接:接管标记清空
			st.shift = 0                   // 新连接，还没插过字节
			st.shiftPts = st.shiftPts[:0]
			st.compInsPts = st.compInsPts[:0]
			st.compSrvAck = ack            // 先用客户端这帧的 ack 兜底，收到服务端数据后再抬高
			st.compSrvSeeded = true
			st.inExpSeeded = false // 新连接:入向重组重置
			st.inAligned = false   // 新连接:解码重新锚定
			st.pendingServerAcks = nil // 新连接:待签收清空
			st.inBuf = nil
			st.inStream = st.inStream[:0]
			st.hasBase = false
			st.compSeq = aseq              // appseq 从这条连接当前值接着走
			st.compSeqBySeq = map[uint32]uint32{} // 新连接:重传->appseq 映射清空
			st.lastInjCursor = -1          // 反刷屏游标记录清空
			st.lastInjCount = 0
			st.compSeeded = true
			st.compTS = ts
			st.compReady = true
			st.compWaitReply = false
			st.compWaitAck = false
			st.compCapped = false
			// 影子模式：游标跟着客户端走（往下错 GAP 个 id 取"客户端下面那页"，形成双倍覆盖）。
			if compShadow {
				if c := compDecodeCursor(body); c > 1000 {
					gap := int64(envMs("STZB_SHADOW_GAP", 200))
					st.cursor = c - gap
					if st.cursor < 20 {
						st.cursor = c
					}
				}
			}
			locked = true
			onLocked = true
			// 锁定帧本身不改号、原样放行；之后在这条连接上插第一帧。
			trigFirst = true
			fmt.Printf("[%s] [comp] 锁定报表连接 sport=%d ack=%d seqEnd=%d appseq=%d\n",
				time.Now().Format("15:04:05"), sport, ack, seq+uint32(plen), aseq)
		case locked:
			// 锁定连接上的后续帧：刷新 token/ack/字节水位，并把 appseq 改成连续号。
			onLocked = true
			st.outIP = append(st.outIP[:0], pkt[:ihl]...)
			st.outTCP = append(st.outTCP[:0], tcp[:20]...)
			st.ipHdr = st.outIP
			st.tcpHdr = st.outTCP
			st.liveHdr = append(st.liveHdr[:0], body[:frameHeaderSize]...)
			st.clientAck = ack
			prevFrontier := st.clientEnd // 更新前的前沿,用来判断本帧是不是新数据
			if seq+uint32(plen) > st.clientEnd {
				st.clientEnd = seq + uint32(plen)
			}
			// appseq 分配(严格按字节位置,不按抢锁顺序):
			//  - 同 native seq 的重传 → 复用原 appseq。
			//  - seq < 旧前沿(重传/乱序/网线乱序到达的老段)→ 复用"<=seq 的最近已分配 appseq",
			//    绝不给它一个更大的新号(否则它落在靠前位置却带大号 → appseq 倒挂 → 服务端停 ack)。
			//  - 只有真正推进前沿的新段才 compSeq++。
			if st.compSeqBySeq == nil {
				st.compSeqBySeq = map[uint32]uint32{}
			}
			rewrite := true
			if int32(seq-st.compLockSeq) < 0 {
				// 锁定前就已发出的老段(retransmit):帧里带着客户端原始 appseq,
				// 服务端锁定前已按原号收过。relock 清了 compSeqBySeq 查不到原号,若重写成
				// 我方当前号(偏大)→ 流靠前位置冒大 appseq、还和后面正经帧重号 → 倒挂 →
				// 服务端停 ack、整条报表流 stall(§17 实锤:连接 49992 唯一倒挂就是这个)。
				// 保留原始 appseq、一个字节都不改。
				outAppSeq = binary.BigEndian.Uint32(body[48:52])
				rewrite = false
			} else if prev, ok := st.compSeqBySeq[seq]; ok {
				outAppSeq = prev // 精确重传:复用原号
			} else if int32(seq-prevFrontier) < 0 {
				// 老段但不是精确同 seq(乱序/重分段):找 <=seq 的最近已分配号复用,不占新号。
				var bestSeq uint32
				var bestAS uint32
				var found bool
				for s2, as2 := range st.compSeqBySeq {
					if int32(s2-seq) <= 0 && (!found || int32(s2-bestSeq) > 0) {
						bestSeq, bestAS, found = s2, as2, true
					}
				}
				if found {
					outAppSeq = bestAS
				} else {
					outAppSeq = st.compSeq // 没有可参照的,退回当前号(不 ++,至少不超前)
				}
			} else {
				st.compSeq++ // 新数据推进前沿
				outAppSeq = st.compSeq
				st.compSeqBySeq[seq] = st.compSeq
				if len(st.compSeqBySeq) > 4096 { // 防无界增长:清掉(旧段早已被服务端 ack)
					st.compSeqBySeq = map[uint32]uint32{seq: st.compSeq}
				}
			}
			if rewrite {
				binary.BigEndian.PutUint32(body[48:52], outAppSeq)
			}
			if compShadow {
				// 影子模式：每个客户端真 92 后面补恰好一帧（唯一稳回包的位置）。
				// 不等 90009、不流水线、不失败重发——那些是打不中又拖垮连接的注入。
				if cmd == 92 {
					// 游标跟客户端走（往下错 GAP，取"客户端下面那页"）。
					if c := compDecodeCursor(body); c > 1000 {
						gap := int64(envMs("STZB_SHADOW_GAP", 200))
						nv := c - gap
						if nv > 20 {
							st.cursor = nv
						}
					}
					trigNext = true
				}
			} else if cmd == 90009 && st.compWaitAck {
				st.compWaitAck = false
				trigNext = true
			}
		}
	} else if locked {
		onLocked = true
	}
	// 关键修复：按"本帧原生 seq 之前插了多少字节"平移,而不是一律加总 shift。
	// 客户端重传插帧之前的老段时(原生 seq 靠前),只平移它之前的插入量 → 不会压到后插的帧上。
	shift := compShiftForAck(st.compInsPts, seq)
	st.mu.Unlock()

	// 只平移【锁定连接】的 seq；别的连接一个字节都不碰，免得把它们搞 RST。
	if onLocked && shift > 0 {
		binary.BigEndian.PutUint32(tcp[4:8], seq+shift)
		fixChecksums(pkt)
	} else if magic && onLocked {
		// 锁定连接上我们改了 appseq，需要重算校验和（即使 shift==0）。
		fixChecksums(pkt)
	}
	if compDbg && onLocked {
		cmd := uint32(0)
		var cc int64 = -1
		if magic {
			cmd = binary.BigEndian.Uint32(body[44:48])
			if cmd == 92 {
				cc = compDecodeCursor(body) // 客户端 92 的游标:看是否和我方自驱游标撞车(服务端只答一次)
			}
		}
		ack, _ := tcpAck(pkt)
		compTrace(fmt.Sprintf("OUT nativeSeq=%d sentSeq=%d ack=%d len=%d fl=%s cmd=%d shift=%d appseq=%d cliCursor=%d", seq, seq+shift, ack, plen, tcpFlagsStr(pkt), cmd, shift, outAppSeq, cc))
	}
	// 围栏:记录最近客户端 magic 帧时间,围栏驱动据此判断"客户端安静"才注入。
	if magic && onLocked {
		st.mu.Lock()
		st.lastClientFrame = time.Now()
		st.mu.Unlock()
	}
	sendDivert(h, pkt, st.sendAddr(addr))

	// 围栏模式:注入全部由 fence 驱动 goroutine 串行推进,这里不触发(避免抢序)。
	if os.Getenv("STZB_FENCE") == "1" {
		return
	}

	if trigFirst {
		// 锁定后:先补发 885+7041(打开报表会话,竞品开场帧),再启动自驱注入。
		if os.Getenv("STZB_UIKEEP") == "1" {
			go func() {
				compInjectUI(h, addr, st, 885)
				compInjectUI(h, addr, st, 7041)
				st.mu.Lock()
				st.uiOpenedAt = time.Now()
				st.uiKeepAt = time.Now() // 开场即算一次保活,55s 后再周期补
				st.mu.Unlock()
				compInject(h, addr, st)
			}()
		} else {
			go compInject(h, addr, st)
		}
	} else if trigNext {
		go func() {
			time.Sleep(time.Duration(envMs("STZB_NEXT_MS", 250)) * time.Millisecond)
			compInject(h, addr, st)
		}()
	}
}

func compInject(h uintptr, addr []byte, st *state) {
	st.mu.Lock()
	if listenOnly {
		st.mu.Unlock() // 纯被动(STZB_LISTEN_ONLY=1)：comp 模式下也绝不注入，只被动抓客户端自己的突发
		return
	}
	if !st.compReady || st.liveHdr == nil || st.outIP == nil || st.outTCP == nil {
		st.mu.Unlock()
		return
	}
	if os.Getenv("STZB_ONESHOT") == "1" && st.inserted >= 1 {
		st.mu.Unlock() // 单发静默验证：只注入 1 次，之后纯被动接收服务端突发（验证一请求是否回多页）
		return
	}
	if st.compWaitReply && !compShadow {
		st.mu.Unlock() // 非影子模式：单帧在途，等回包
		return
	}
	// 反刷屏(2026-11-27 根因:服务端对同一游标只答一次,重问静默丢弃,见上方 A1 注释)。
	// 同一游标最多问 2 次(容错一次丢包),之后不再重发——等解码推进游标再发新号,否则认栽。
	// compWatchdog 的重发也被这里挡掉。放在 compSeq++ 之前,避免白占 appseq 造成空洞。
	if !compShadow {
		if st.cursor == st.lastInjCursor {
			if st.lastInjCount >= 2 {
				st.mu.Unlock()
				return
			}
			st.lastInjCount++
		} else {
			st.lastInjCursor = st.cursor
			st.lastInjCount = 1
		}
	}
	// 安全阀：STZB_MAX_INJECT>0 时，插够 N 帧就停（只验证服务端认不认，不做长跑）。
	// 首次实验建议 STZB_MAX_INJECT=3，看有没有回包，几乎零风险。
	if mx := envMs("STZB_MAX_INJECT", 0); mx > 0 && st.inserted >= mx {
		if !st.compCapped {
			st.compCapped = true
			fmt.Printf("[%s] [comp] 已插满 %d 帧（STZB_MAX_INJECT），停止注入，仅放行\n",
				time.Now().Format("15:04:05"), mx)
		}
		st.mu.Unlock()
		return
	}
	tpl := append([]byte(nil), st.liveHdr...)
	ip := append([]byte(nil), st.outIP...)
	tcp := append([]byte(nil), st.outTCP...)
	if !st.hasBase {
		st.base = st.clientEnd
		st.hasBase = true
	}
	st.compSeq++
	appSeq := st.compSeq
	st.compTS += uint32(envMs("STZB_TS_STEP", 22))
	ts := st.compTS
	cursor := st.cursor // 0 = 最新页（抓包实测竞品首帧就是游标 0）
	upper := st.upper
	// 竞品抓包实证（comp.pcapng，50878 连接 307 个 92 请求全部）：请求体恒为
	// [[1,2],[1,3],[-1],<游标>,0]——最后一个字段永远是 0，不是本页 max。
	// 旧代码在首页解出后把它填成 st.upper(非零)，导致自驱注入的 92 被服务端忽略、
	// 停手即断供（2026-11-27 实测：客户端滑动期解出的页都是客户端自己 92 的回包，
	// 我们注入的 92 零回包）。默认改回 0 对齐竞品；STZB_COMP_UPPER=1 恢复旧行为做对比。
	if os.Getenv("STZB_COMP_UPPER") != "1" {
		upper = 0
	}
	insertSeq := st.clientEnd + st.shift
	// 关键：ack 用服务端发送水位（已收到的全部数据），而不是客户端那帧的旧 ack。
	ack := st.clientAck
	if st.compSrvSeeded {
		ack = st.compSrvAck
	}
	st.compWaitReply = true
	st.compLastAt = time.Now()
	st.inserted++
	frame := buildFrame(tpl, appSeq, ts, cursor, upper)
	nativeFrontier := st.clientEnd // 插帧时客户端原生 seq 前沿(本帧逻辑上插在它后面)
	st.shift += uint32(len(frame))
	// 下行 ack 用的断点(服务端 seq 空间)：此帧占 [insertSeq, insertSeq+len)。
	st.shiftPts = append(st.shiftPts, shiftPt{end: insertSeq + uint32(len(frame)), cum: st.shift})
	// 上行 seq 用的断点(客户端原生 seq 空间)：原生 seq >= nativeFrontier 的帧才算上本帧。
	st.compInsPts = append(st.compInsPts, shiftPt{end: nativeFrontier, cum: st.shift})
	st.lastSent = time.Now()
	st.mu.Unlock()

	pkt := wrapFrame(ip, tcp, frame, insertSeq, ack)
	if compDbg {
		// 整帧 hex(用于和竞品 comp.pcapng 里被服务端应答的 92 逐字节比对:
		// 找服务端"收了却不答"我方注入 92 的那个隐蔽字节/字段差)。
		compTrace(fmt.Sprintf("INJ insertSeq=%d ack=%d len=%d appseq=%d cursor=%d hex=%x", insertSeq, ack, len(frame), appSeq, cursor, frame))
	}
	if pkt == nil || !sendDivert(h, pkt, st.sendAddr(addr)) {
		st.mu.Lock()
		st.compWaitReply = false
		if st.shift >= uint32(len(frame)) {
			st.shift -= uint32(len(frame))
		}
		if n := len(st.shiftPts); n > 0 {
			st.shiftPts = st.shiftPts[:n-1]
		}
		if n := len(st.compInsPts); n > 0 {
			st.compInsPts = st.compInsPts[:n-1]
		}
		st.inserted--
		st.mu.Unlock()
		return
	}
	rememberInjected(frame)
	fmt.Printf("[%s] [comp] 插入 92 游标=%d appseq=%d ts=%d (%d字节)\n",
		time.Now().Format("15:04:05"), cursor, appSeq, ts, len(frame))
}

// compSendAck 在锁定连接上插一帧 cmd=90009 的应用层签收（body=回包 msgID）。
// 竞品实证的节奏：收到一页 → 90009 签收这页 → 再发下一个 92。服务端把「发下一页」
// 绑在收到对上一页的签收上；少了这步，连插的 92 多半不回包。
func compSendAck(h uintptr, addr []byte, st *state, msgID uint32) {
	if msgID == 0 || os.Getenv("STZB_COMP_ACK") == "0" {
		return
	}
	st.mu.Lock()
	if !st.compReady || st.liveHdr == nil || st.outIP == nil || st.outTCP == nil {
		st.mu.Unlock()
		return
	}
	hdr := append([]byte(nil), st.liveHdr...)
	ip := append([]byte(nil), st.outIP...)
	tcp := append([]byte(nil), st.outTCP...)
	st.compSeq++
	appSeq := st.compSeq
	st.compTS += uint32(envMs("STZB_TS_STEP", 22))
	ts := st.compTS
	insertSeq := st.clientEnd + st.shift
	ack := st.clientAck
	if st.compSrvSeeded {
		ack = st.compSrvAck
	}
	nativeFrontier := st.clientEnd // 插帧时客户端原生 seq 前沿（与 compInject 一致）
	frame := buildFrameRaw(hdr, appSeq, ts, strconv.FormatUint(uint64(msgID), 10))
	st.shift += uint32(len(frame))
	st.shiftPts = append(st.shiftPts, shiftPt{end: insertSeq + uint32(len(frame)), cum: st.shift})
	// 关键修复（2026-11-27）：compSendAck 插的 90009 签收帧也占了 shift 字节，
	// 出向平移断点 compInsPts 必须同步追加，否则客户端后续帧按偏小的 shift 平移、
	// seq 压到我们插的 90009 上 → 服务端 seq 错乱、停止 ack → 自驱卡死并 RST。
	// (旧代码只追加了入向 shiftPts，漏了出向 compInsPts——影子模式不走这条,所以只在自驱暴雷。)
	st.compInsPts = append(st.compInsPts, shiftPt{end: nativeFrontier, cum: st.shift})
	st.mu.Unlock()

	pkt := wrapFrame(ip, tcp, frame, insertSeq, ack)
	if pkt == nil || !sendDivert(h, pkt, st.sendAddr(addr)) {
		st.mu.Lock()
		if st.shift >= uint32(len(frame)) {
			st.shift -= uint32(len(frame))
		}
		if n := len(st.shiftPts); n > 0 {
			st.shiftPts = st.shiftPts[:n-1]
		}
		if n := len(st.compInsPts); n > 0 {
			st.compInsPts = st.compInsPts[:n-1]
		}
		st.mu.Unlock()
		return
	}
	rememberInjected(frame)
	if compDbg {
		compTrace(fmt.Sprintf("ACK90009 insertSeq=%d appseq=%d len=%d msgID=%d", insertSeq, appSeq, len(frame), msgID))
	}
}

// compInjectUI 复刻客户端的 UI 活动帧(885/7041/694/90006):取存下的模板,用当前连接的
// token/头 + 新 appseq/ts 重封(载荷按 ts 重异或),插进锁定连接。让服务端看到"用户正活跃在
// 战报页",保持供报模式、连接不转冷。cmd 模板不存在就跳过。
func compInjectUI(h uintptr, addr []byte, st *state, cmd uint32) {
	st.mu.Lock()
	if !st.compReady || st.liveHdr == nil || st.outIP == nil || st.outTCP == nil || st.uiTpl == nil {
		st.mu.Unlock()
		return
	}
	tpl := st.uiTpl[cmd]
	if len(tpl) < frameHeaderSize {
		st.mu.Unlock()
		return
	}
	hdr := append([]byte(nil), st.liveHdr...)
	ip := append([]byte(nil), st.outIP...)
	tcp := append([]byte(nil), st.outTCP...)
	st.compSeq++
	appSeq := st.compSeq
	st.compTS += uint32(envMs("STZB_TS_STEP", 22))
	ts := st.compTS
	insertSeq := st.clientEnd + st.shift
	ack := st.clientAck
	if st.compSrvSeeded {
		ack = st.compSrvAck
	}
	nativeFrontier := st.clientEnd
	oldKey := byte(binary.BigEndian.Uint32(tpl[52:56]) & 0xff)
	newKey := byte(ts & 0xff)
	plainLen := len(tpl) - frameHeaderSize
	frame := make([]byte, frameHeaderSize+plainLen)
	copy(frame, hdr[:frameHeaderSize]) // 当前连接 token/头(含 [56]=0x05)
	binary.BigEndian.PutUint32(frame[0:4], uint32(len(frame)-4))
	binary.BigEndian.PutUint32(frame[44:48], cmd)
	binary.BigEndian.PutUint32(frame[48:52], appSeq)
	binary.BigEndian.PutUint32(frame[52:56], ts)
	for i := 0; i < plainLen; i++ { // 载荷:模板明文(解旧 ts)再按新 ts 异或
		frame[frameHeaderSize+i] = (tpl[frameHeaderSize+i] ^ oldKey) ^ newKey
	}
	st.shift += uint32(len(frame))
	st.shiftPts = append(st.shiftPts, shiftPt{end: insertSeq + uint32(len(frame)), cum: st.shift})
	st.compInsPts = append(st.compInsPts, shiftPt{end: nativeFrontier, cum: st.shift})
	st.mu.Unlock()

	pkt := wrapFrame(ip, tcp, frame, insertSeq, ack)
	if pkt == nil || !sendDivert(h, pkt, st.sendAddr(addr)) {
		st.mu.Lock()
		if st.shift >= uint32(len(frame)) {
			st.shift -= uint32(len(frame))
		}
		if n := len(st.shiftPts); n > 0 {
			st.shiftPts = st.shiftPts[:n-1]
		}
		if n := len(st.compInsPts); n > 0 {
			st.compInsPts = st.compInsPts[:n-1]
		}
		st.mu.Unlock()
		return
	}
	rememberInjected(frame)
	if compDbg {
		compTrace(fmt.Sprintf("UIKEEP inject cmd=%d insertSeq=%d appseq=%d len=%d", cmd, insertSeq, appSeq, len(frame)))
	}
}

func compInbound(h uintptr, pkt, addr []byte, st *state) {
	if len(pkt) < 40 || pkt[0]>>4 != 4 {
		sendDivertIn(h, pkt, st.sendAddr(addr))
		return
	}
	ihl := int(pkt[0]&0x0f) * 4
	tcpIn := pkt[ihl:]
	dstPort := binary.BigEndian.Uint16(tcpIn[2:4]) // 客户端那一侧的端口
	st.mu.Lock()
	onLocked := st.outKey != 0 && dstPort == st.outKey
	st.mu.Unlock()
	if !onLocked {
		// 不是锁定的报表连接：原样放行，别碰它的 ack，也别喂给解包器。
		sendDivertIn(h, pkt, st.sendAddr(addr))
		return
	}
	if compDbg {
		iseq, _ := tcpSeq(pkt)
		iack, _ := tcpAck(pkt)
		iln, _ := tcpPayloadLen(pkt)
		st.mu.Lock()
		s := compShiftForAck(st.shiftPts, iack)
		st.mu.Unlock()
		compTrace(fmt.Sprintf("IN  seq=%d ack=%d len=%d fl=%s  ackFix-=%d", iseq, iack, iln, tcpFlagsStr(pkt), s))
		// 入向小帧 dump:确认"自注入后服务端那个 14B 回应"的身份。
		// 竞品 pcap 实测该帧 = cmd=90008 服务端心跳(0000000a 00015f98 00000000 05 a8),
		// 非错误码、非对我方 92 的应答。小帧带 cmd 能区分心跳 vs 真·应答/错误帧。
		if ipl, okp := tcpPayload(pkt); okp && len(ipl) > 0 && len(ipl) < 64 {
			icmd := uint32(0)
			if len(ipl) >= 8 {
				icmd = binary.BigEndian.Uint32(ipl[4:8])
			}
			compTrace(fmt.Sprintf("IN-small cmd=%d hex=%x", icmd, ipl))
		}
	}
	// 抬高服务端发送水位：收到的每段数据都把 compSrvAck 推到 (seq+len)。
	if inSeq, oks := tcpSeq(pkt); oks {
		if pl, okp := tcpPayloadLen(pkt); okp && pl > 0 {
			end := inSeq + uint32(pl)
			st.mu.Lock()
			if !st.compSrvSeeded || int32(end-st.compSrvAck) > 0 {
				st.compSrvAck = end
				st.compSrvSeeded = true
			}
			st.mu.Unlock()
		}
	}
	body, hasBody := tcpPayload(pkt)
	if hasBody && len(body) > 0 {
		inSeq, _ := tcpSeq(pkt)
		st.mu.Lock()
		st.compFeedInbound(inSeq, body) // 按 seq 排序
		raws := st.compParseStream()    // 从有序流逐帧取出 92 回包
		// 非 92 服务端推送帧(5028/2100/2200/694 等)逐个发 90009 签收其 msgID。
		// 竞品实证:服务端穿插推这些帧、每个要签收,不签就停发下一页(= 答1个就停的真因)。
		srvAcks := st.pendingServerAcks
		st.pendingServerAcks = nil
		st.mu.Unlock()
		if !compShadow {
			for _, mid := range srvAcks {
				compSendAck(h, addr, st, mid)
			}
		}
		for _, raw := range raws {
			if len(raw) < 12 {
				continue
			}
			page := inflate(raw)
			msgID := binary.BigEndian.Uint32(raw[8:12])
			st.mu.Lock()
			st.pages++
			st.lastMsgID = msgID // 保活心跳复用这个 msgID 签收
			st.lastReply = time.Now()
			st.compWaitReply = false
			mn, mx, cnt := minAiid(page), maxAiid(page), countAiid(page)
			if mx > 0 && st.upper == 0 {
				st.upper = mx
			}
			if cut := os.Getenv("STZB_STOP_BEFORE"); cut != "" {
				if v, e := strconv.ParseInt(cut, 10, 64); e == nil && v > 0 {
					if mt := maxTime(page); mt > 0 && mt < v {
						st.mu.Unlock()
						fmt.Printf("[%s] [comp] 已翻到 %s，早于目标，任务完成退出\n",
							time.Now().Format("15:04:05"), time.Unix(mt, 0).Format("01-02 15:04"))
						os.Exit(0)
					}
				}
			}
			if mn > 0 {
				st.prevMin = mn
				st.cursor = mn
			} else if st.cursor > 200 {
				st.cursor -= 150
			}
			st.compWaitAck = false
			pages, cur := st.pages, st.cursor
			st.mu.Unlock()
			fmt.Printf("[%s] [comp] 页%d n=%d min=%d max=%d 下一页游标=%d msgID=%d\n",
				time.Now().Format("15:04:05"), pages, cnt, mn, mx, cur, msgID)
			if dumpPath := os.Getenv("STZB_DUMP"); dumpPath != "" {
				if f, ferr := os.OpenFile(dumpPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); ferr == nil {
					fmt.Fprintf(f, "92 %s\n", hex.EncodeToString(page))
					f.Close()
				}
			}
			if !compShadow && os.Getenv("STZB_FENCE") != "1" {
				go func(mid uint32) {
					compSendAck(h, addr, st, mid)
					if d := envMs("STZB_NEXT_MS", 120); d > 0 {
						time.Sleep(time.Duration(d) * time.Millisecond)
					}
					compInject(h, addr, st)
				}(msgID)
			} else if os.Getenv("STZB_FENCE") == "1" {
				// 围栏模式:解页后只补签收(保活),下一次注入由 fence 驱动按节奏推进。
				go compSendAck(h, addr, st, msgID)
			}
		}
	}
	// ack 反向平移：按「被确认那段数据当时的 shift」减，不能一律减总 shift。
	ack, ok := tcpAck(pkt)
	if ok {
		st.mu.Lock()
		s := compShiftForAck(st.shiftPts, ack)
		st.mu.Unlock()
		if s > 0 && ack >= s {
			tcp := pkt[ihl:]
			binary.BigEndian.PutUint32(tcp[8:12], ack-s)
			fixChecksums(pkt)
		}
	}
	// 接管态:这条连接已被我方独占(客户端已 FIN 关掉它的 socket)。入向数据只喂解码器(上面已做),
	// 绝不回放给客户端 OS——否则已关的 socket 会对"意外数据"回 RST、搅乱服务端连接(上次吞 FIN
	// 翻车的根)。改由我方给服务端发纯 ACK,填补 ACK 真空(客户端已退场、不会再 ACK),
	// 服务端数据永远有人签收、不卡重传。
	st.mu.Lock()
	taken := st.taken && st.outKey != 0 && dstPort == st.outKey
	st.mu.Unlock()
	if os.Getenv("STZB_TAKEOVER") == "1" && !compShadow && taken {
		inFlags := byte(0)
		if len(tcpIn) >= 14 {
			inFlags = tcpIn[13]
		}
		if inFlags&0x04 != 0 { // 服务端 RST:影子连接真死,解除接管(放行 RST,下次客户端 92 重锁)
			st.mu.Lock()
			st.taken = false
			st.mu.Unlock()
			sendDivertIn(h, pkt, st.sendAddr(addr))
			return
		}
		compSendServerAck(h, st, addr) // 我方替客户端给服务端发 ACK
		return                         // 不回放给客户端 OS(隔离)
	}
	sendDivertIn(h, pkt, st.sendAddr(addr))
}

// compSendServerAck 在接管的影子连接上,替已退场的客户端给服务端发一个纯 ACK(len=0),
// ack=服务端已收水位(compSrvAck),seq=我方当前注入前沿。填补"客户端不再 ACK"的真空,
// 让服务端的报表数据永远有人签收、不会重传卡死。
func compSendServerAck(h uintptr, st *state, addr []byte) {
	st.mu.Lock()
	if st.outIP == nil || st.outTCP == nil {
		st.mu.Unlock()
		return
	}
	ip := append([]byte(nil), st.outIP...)
	tcp := append([]byte(nil), st.outTCP...)
	seq := st.clientEnd + st.shift
	ack := st.clientAck
	if st.compSrvSeeded {
		ack = st.compSrvAck
	}
	st.mu.Unlock()
	pkt := wrapFrame(ip, tcp, nil, seq, ack) // 空 frame = 纯 TCP header
	if pkt == nil {
		return
	}
	// 纯 ACK(清掉 wrapFrame 默认的 PSH 位)
	ihl := len(ip)
	if len(pkt) >= ihl+14 {
		pkt[ihl+13] = 0x10
		fixChecksums(pkt)
	}
	sendDivert(h, pkt, st.sendAddr(addr))
}

// compWatchdog：单帧在途但久无回包 → 重发。影子模式不重发（打不中的重发只会拖垮连接）。
func compWatchdog(h uintptr, addr []byte, st *state) {
	if compShadow {
		return
	}
	if os.Getenv("STZB_ONESHOT") == "1" {
		return // 单发静默：不重发，纯被动接收服务端突发
	}
	st.mu.Lock()
	stuck := st.compReady && st.compWaitReply && !st.compLastAt.IsZero() &&
		time.Since(st.compLastAt) > time.Duration(envMs("STZB_RETX_MS", 2500))*time.Millisecond
	if stuck {
		st.compWaitReply = false
	}
	cur := st.cursor
	st.mu.Unlock()
	if stuck {
		fmt.Printf("[%s] [comp] %dms 无回包，重发游标 %d\n",
			time.Now().Format("15:04:05"), envMs("STZB_RETX_MS", 2500), cur)
		compInject(h, addr, st)
	}
}

// patchFrameCursor 把整帧（57 字节头 + 异或载荷）里"游标那个数字"就地改写成 target，
// 其余字节一个都不动（appseq/ts/cmd/token 全部保留，长度不变）。
// 用途：拿客户端真实帧当模板，只换游标，塞进字节流末尾让服务端回历史页。
func patchFrameCursor(frame []byte, target int64) bool {
	n := len(frame) - frameHeaderSize
	if n <= 0 {
		return false
	}
	key := frame[55]
	pl := make([]byte, n)
	for i := 0; i < n; i++ {
		pl[i] = frame[frameHeaderSize+i] ^ key
	}
	s := string(pl)
	idxs := digitRe.FindAllStringIndex(s, -1)
	if len(idxs) < 2 {
		return false
	}
	seg := idxs[len(idxs)-2]
	c0, err := strconv.ParseInt(s[seg[0]:seg[1]], 10, 64)
	if err != nil || c0 <= 0 {
		return false
	}
	npl, ok := rewriteCursor(s, c0, target)
	if !ok || len(npl) != n {
		return false
	}
	for i := 0; i < n; i++ {
		frame[frameHeaderSize+i] = npl[i] ^ key
	}
	return true
}

// buildFrameRaw 用给定 57 字节头 + 任意请求体组一帧（请求体按 ts 低字节异或）。
func buildFrameRaw(hdr []byte, appSeq, ts uint32, payload string) []byte {
	frame := make([]byte, frameHeaderSize+len(payload))
	copy(frame, hdr[:frameHeaderSize])
	binary.BigEndian.PutUint32(frame[0:4], uint32(len(frame)-4))
	binary.BigEndian.PutUint32(frame[44:48], 90009)
	binary.BigEndian.PutUint32(frame[48:52], appSeq)
	binary.BigEndian.PutUint32(frame[52:56], ts)
	key := byte(ts & 0xff)
	for i := 0; i < len(payload); i++ {
		frame[frameHeaderSize+i] = payload[i] ^ key
	}
	return frame
}
func buildFrame(tpl []byte, appSeq, ts uint32, cursor, upper int64) []byte {
	payload := fmt.Sprintf(payloadF, cursor, upper)
	frame := make([]byte, frameHeaderSize+len(payload))
	copy(frame, tpl[:frameHeaderSize])
	binary.BigEndian.PutUint32(frame[0:4], uint32(len(frame)-4))
	// 模板可能来自 90009 签收帧（tpl_live.hex），cmd 必须强制写成 92，
	// 否则插进去的是「签收帧 + 92 请求体」，服务端直接忽略（实测 0 受理）。
	binary.BigEndian.PutUint32(frame[44:48], 92)
	binary.BigEndian.PutUint32(frame[48:52], appSeq)
	binary.BigEndian.PutUint32(frame[52:56], ts)
	key := byte(ts & 0xff)
	for i := 0; i < len(payload); i++ {
		frame[frameHeaderSize+i] = payload[i] ^ key
	}
	return frame
}

var wrapBuilt int

func wrapFrame(ipHdr, tcpHdr, frame []byte, seq, ack uint32) []byte {
	if wrapBuilt < 5 && len(ipHdr) >= 20 {
		wrapBuilt++
		fmt.Printf("[wrap] src=%d.%d.%d.%d dst=%d.%d.%d.%d sport=%d dport=%d frameLen=%d\n",
			ipHdr[12], ipHdr[13], ipHdr[14], ipHdr[15], ipHdr[16], ipHdr[17], ipHdr[18], ipHdr[19],
			int(tcpHdr[0])<<8|int(tcpHdr[1]), int(tcpHdr[2])<<8|int(tcpHdr[3]), len(frame))
	}
	ihl := len(ipHdr)
	thl := len(tcpHdr)
	pkt := make([]byte, ihl+thl+len(frame))
	copy(pkt[:ihl], ipHdr)
	copy(pkt[ihl:ihl+thl], tcpHdr)
	binary.BigEndian.PutUint16(pkt[2:4], uint16(len(pkt)))
	binary.BigEndian.PutUint16(pkt[6:8], 0x4000)
	tcp := pkt[ihl:]
	binary.BigEndian.PutUint32(tcp[4:8], seq)
	binary.BigEndian.PutUint32(tcp[8:12], ack)
	tcp[12] = byte(thl/4) << 4
	tcp[13] = 0x18
	binary.BigEndian.PutUint16(tcp[14:16], 65535)
	binary.BigEndian.PutUint16(tcp[18:20], 0)
	copy(tcp[thl:], frame)
	fixChecksums(pkt)
	return pkt
}

// collect 把入向段按 TCP seq 重组成有序流，再用 92+zlib 锚点取出其中所有完整 92 页入队。
// 这与 comp 模式的入向解包同源（compFeedInbound + compParseStream），彻底解决旧版
// 「只认段开头单帧、段内多帧只取一帧、帧头跨段/跟在非 92 帧后就整页丢失」的丢页问题。
func (st *state) collect(seq uint32, body []byte) {
	st.compFeedInbound(seq, body)
	if pgs := st.compParseStream(); len(pgs) > 0 {
		st.pageRaws = append(st.pageRaws, pgs...)
	}
}

// takePage 从页队列弹出一页（原始压缩帧 → 解压后的页 + msgID）。一个入向包里取不完的页
// 留在队列里，由后续入向包继续弹出，不丢。
func (st *state) takePage() (bool, []byte, uint32) {
	for len(st.pageRaws) > 0 {
		raw := st.pageRaws[0]
		st.pageRaws = st.pageRaws[1:]
		if len(raw) < 12 {
			continue
		}
		if st.pages < 3 {
			os.WriteFile(fmt.Sprintf(`C:\Users\User\Desktop\moneyyyy\wd\page_%d.bin`, st.pages), inflate(raw), 0644)
		}
		return true, inflate(raw), binary.BigEndian.Uint32(raw[8:12])
	}
	return false, nil, 0
}

func inflate(raw []byte) []byte {
	if len(raw) < 18 {
		return raw
	}
	body := raw[16:]
	for i := 0; i+2 < len(body) && i < 8; i++ {
		if body[i] == 0x78 && (body[i+1] == 0x9c || body[i+1] == 0x01 || body[i+1] == 0xda) {
			r, err := zlib.NewReader(bytes.NewReader(body[i:]))
			if err != nil {
				continue
			}
			out, err := io.ReadAll(r)
			r.Close()
			if err == nil && len(out) > 0 {
				return out
			}
		}
	}
	return body
}

func maxAiid(page []byte) int64 {
	best := int64(0)
	for _, m := range aiidRe.FindAllSubmatch(page, -1) {
		v, err := strconv.ParseInt(string(m[1]), 10, 64)
		if err != nil || v <= 0 {
			continue
		}
		if v > best {
			best = v
		}
	}
	return best
}

// maxTime 取一页里最新的战报时间（unix 秒），用于「翻到几天前就停」。
func maxTime(page []byte) int64 {
	var mx int64
	for _, m := range timeRe.FindAllSubmatch(page, -1) {
		if v, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil && v > mx {
			mx = v
		}
	}
	return mx
}

func countAiid(page []byte) int {
	n := 0
	for _, m := range aiidRe.FindAllSubmatch(page, -1) {
		if v, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil && v > 0 {
			n++
		}
	}
	return n
}

func minAiid(page []byte) int64 {
	best := int64(0)
	for _, m := range aiidRe.FindAllSubmatch(page, -1) {
		v, err := strconv.ParseInt(string(m[1]), 10, 64)
		if err != nil || v <= 0 {
			continue
		}
		if best == 0 || v < best {
			best = v
		}
	}
	return best
}

// rewriteCursor：把请求明文里的游标（值为 c0 的那个十进制数）换成 target，
// 总长度必须保持不变（TCP 载荷长度不能变），所以位数不同时把目标钳到同位数区间。
func rewriteCursor(plain string, c0, target int64) (string, bool) {
	locs := digitRe.FindAllStringIndex(plain, -1)
	for i := len(locs) - 1; i >= 0; i-- {
		s := plain[locs[i][0]:locs[i][1]]
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v != c0 || c0 <= 0 {
			continue
		}
		d := len(s)
		t := target
		if ts := strconv.FormatInt(t, 10); len(ts) != d {
			if len(ts) < d {
				t = 1
				for k := 1; k < d; k++ {
					t *= 10
				}
			} else {
				t = 1
				for k := 0; k < d; k++ {
					t *= 10
				}
				t--
			}
		}
		return plain[:locs[i][0]] + strconv.FormatInt(t, 10) + plain[locs[i][1]:], true
	}
	return "", false
}

// rewriteLastNumber：把明文里最后一个十进制数换成 v，位数不同则不动。
func rewriteLastNumber(plain string, v int64) (string, bool) {
	locs := digitRe.FindAllStringIndex(plain, -1)
	if len(locs) == 0 || v <= 0 {
		return plain, false
	}
	last := locs[len(locs)-1]
	s := strconv.FormatInt(v, 10)
	if len(s) != last[1]-last[0] {
		return plain, false
	}
	return plain[:last[0]] + s + plain[last[1]:], true
}

func payloadCursor(frame []byte) (int64, int64, bool) {
	if len(frame) <= frameHeaderSize {
		return 0, 0, false
	}
	key := frame[55]
	plain := make([]byte, len(frame)-frameHeaderSize)
	for i := range plain {
		plain[i] = frame[frameHeaderSize+i] ^ key
	}
	var cursor, upper int64
	n, err := fmt.Sscanf(string(plain), "[[1,2],[1,3],[-1],%d,%d]", &cursor, &upper)
	if err != nil || n != 2 {
		return 0, 0, false
	}
	return cursor, upper, true
}

func cursorOf(payload []byte) int64 {
	if c, _, ok := payloadCursor(append(make([]byte, frameHeaderSize), payload...)); ok {
		return c
	}
	return 0
}

func clone(b []byte) []byte {
	out := make([]byte, len(b))
	copy(out, b)
	return out
}

func gamePorts() []int {
	out := []int{8001, 25003}
	if v := os.Getenv("STZB_PORTS"); v != "" {
		for _, f := range strings.Split(v, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil && n > 0 {
				out = append(out, n)
			}
		}
	}
	return out
}

func isGamePort(p uint16) bool {
	for _, x := range gamePorts() {
		if int(p) == x {
			return true
		}
	}
	return false
}

func toServer(pkt []byte) bool {
	if len(pkt) < 40 || pkt[0]>>4 != 4 || pkt[9] != 6 {
		return false
	}
	tcp := pkt[int(pkt[0]&0x0f)*4:]
	return isGamePort(binary.BigEndian.Uint16(tcp[2:4]))
}

func tcpSeq(pkt []byte) (uint32, bool) {
	if len(pkt) < 40 || pkt[9] != 6 {
		return 0, false
	}
	tcp := pkt[int(pkt[0]&0x0f)*4:]
	return binary.BigEndian.Uint32(tcp[4:8]), true
}

func tcpAck(pkt []byte) (uint32, bool) {
	if len(pkt) < 40 || pkt[9] != 6 {
		return 0, false
	}
	tcp := pkt[int(pkt[0]&0x0f)*4:]
	return binary.BigEndian.Uint32(tcp[8:12]), true
}

func tcpPayloadLen(pkt []byte) (int, bool) {
	if len(pkt) < 40 || pkt[9] != 6 {
		return 0, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	ipTotal := int(binary.BigEndian.Uint16(pkt[2:4]))
	tcp := pkt[ihl:]
	if len(tcp) < 20 {
		return 0, false
	}
	thl := int(tcp[12]>>4) * 4
	if ipTotal <= ihl+thl {
		return 0, true
	}
	return ipTotal - ihl - thl, true
}

func tcpPayload(pkt []byte) ([]byte, bool) {
	if len(pkt) < 40 || pkt[9] != 6 {
		return nil, false
	}
	ihl := int(pkt[0]&0x0f) * 4
	ipTotal := int(binary.BigEndian.Uint16(pkt[2:4]))
	tcp := pkt[ihl:]
	if len(tcp) < 20 {
		return nil, false
	}
	thl := int(tcp[12]>>4) * 4
	if ipTotal <= ihl+thl {
		return nil, false
	}
	end := ipTotal
	if end > len(pkt) {
		end = len(pkt)
	}
	if end <= ihl+thl {
		return nil, false
	}
	return pkt[ihl+thl : end], true
}

func fixChecksums(pkt []byte) {
	if len(pkt) < 40 || pkt[0]>>4 != 4 {
		return
	}
	ihl := int(pkt[0]&0x0f) * 4
	binary.BigEndian.PutUint16(pkt[10:12], 0)
	binary.BigEndian.PutUint16(pkt[10:12], ipChecksum(pkt[:ihl]))
	tcp := pkt[ihl:]
	thl := int(tcp[12]>>4) * 4
	if len(tcp) < thl {
		return
	}
	binary.BigEndian.PutUint16(tcp[16:18], 0)
	var sum uint32
	sum = sum16(sum, pkt[12:20])
	sum = sum16(sum, []byte{0, pkt[9]})
	sum = sum16(sum, []byte{0, byte(len(tcp))})
	sum = sum16(sum, tcp)
	binary.BigEndian.PutUint16(tcp[16:18], ^fold16(sum))
}

func ipChecksum(h []byte) uint16 {
	var sum uint32
	sum = sum16(sum, h)
	return ^fold16(sum)
}

func sum16(sum uint32, b []byte) uint32 {
	for i := 0; i+1 < len(b); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i : i+2]))
	}
	if len(b)%2 == 1 {
		sum += uint32(b[len(b)-1]) << 8
	}
	return sum
}

func fold16(sum uint32) uint16 {
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return uint16(sum)
}

func (st *state) sendAddr(addr []byte) []byte {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.outAddr != nil {
		return st.outAddr
	}
	return addr
}

func sendDivert(h uintptr, pkt, addr []byte) bool {
	if len(pkt) == 0 {
		return false
	}
	if pcapReady && os.Getenv("STZB_NOPCAP") != "1" {
		return pcapSend(pkt)
	}
	var sl uint32
	r, _, callErr := procSend.Call(h, uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)),
		uintptr(unsafe.Pointer(&sl)), uintptr(unsafe.Pointer(&addr[0])))
	if sendDbg < 6 {
		sendDbg++
		fmt.Printf("[发送] ret=%d 期望%d 实发%d err=%v addr0=%02x addr1=%02x\n",
			r, len(pkt), sl, callErr, addr[0], addr[1])
	}
	return r != 0
}

// sendDivertIn 专用于「把服务端下行包转发给本机客户端」。
// 必须走 WinDivert.Send 重新注入本机协议栈；用 Npcap 从网卡发出去，包只会跑到链路上，
// 本机客户端永远收不到（实测：客户端 ack 原地不动、服务端不停重传 848 字节，整条连接假死，
// 于是我们插进去的帧也永远等不到服务端 ack —— 这就是"插入 0 受理"的最后一块拼图）。
func sendDivertIn(h uintptr, pkt, addr []byte) bool {
	if len(pkt) == 0 {
		return false
	}
	var sl uint32
	r, _, _ := procSend.Call(h, uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)),
		uintptr(unsafe.Pointer(&sl)), uintptr(unsafe.Pointer(&addr[0])))
	return r != 0
}

// ===== 纯抓包透传(STZB_CAPTURE=<path>):把每个 8001 包原样落成经典 .pcap(linktype=RAW IP),
// 同时原样转发,不做任何修改/注入。用于抓"竞品正在自驱"的双向字节流,和我方 trace 并排比。
var capFile *os.File
var capBuf *bufio.Writer
var capMu sync.Mutex
var captureOnly = os.Getenv("STZB_CAPTURE") != ""

func capInit() {
	p := os.Getenv("STZB_CAPTURE")
	if p == "" {
		return
	}
	f, err := os.Create(p)
	if err != nil {
		fmt.Printf("[cap] 打不开抓包文件 %s: %v\n", p, err)
		return
	}
	// 大缓冲写:爆发时(大量 1452 报表帧)不每包落盘,避免 SNIFF 队列溢出丢包。
	capBuf = bufio.NewWriterSize(f, 1<<20)
	hdr := make([]byte, 24)
	binary.LittleEndian.PutUint32(hdr[0:], 0xa1b2c3d4)
	binary.LittleEndian.PutUint16(hdr[4:], 2)
	binary.LittleEndian.PutUint16(hdr[6:], 4)
	binary.LittleEndian.PutUint32(hdr[16:], 262144)
	binary.LittleEndian.PutUint32(hdr[20:], 101) // LINKTYPE_RAW
	capBuf.Write(hdr)
	capFile = f
	fmt.Printf("[cap] 纯抓包(SNIFF+缓冲)已开:落盘 %s\n", p)
	// 定时 flush,保证不丢最后一截
	go func() {
		for range time.Tick(500 * time.Millisecond) {
			capMu.Lock()
			if capBuf != nil {
				capBuf.Flush()
			}
			capMu.Unlock()
		}
	}()
}

func capWrite(pkt []byte) {
	if capBuf == nil || len(pkt) == 0 {
		return
	}
	capMu.Lock()
	rec := make([]byte, 16)
	now := time.Now()
	binary.LittleEndian.PutUint32(rec[0:], uint32(now.Unix()))
	binary.LittleEndian.PutUint32(rec[4:], uint32(now.Nanosecond()/1000))
	binary.LittleEndian.PutUint32(rec[8:], uint32(len(pkt)))
	binary.LittleEndian.PutUint32(rec[12:], uint32(len(pkt)))
	capBuf.Write(rec)
	capBuf.Write(pkt)
	capMu.Unlock()
}

func openDivert(filter string) (uintptr, error) {
	f, err := syscall.BytePtrFromString(filter)
	if err != nil {
		return 0, err
	}
	// 纯抓包用 SNIFF 标志(0x0001):只复制、不拦截,原包照常流过协议栈,
	// 不转发也不干扰竞品自己的 WinDivert 注入(否则双拦截→重包/丢包打架)。
	var flags uintptr
	if captureOnly {
		flags = 0x0001 // WINDIVERT_FLAG_SNIFF
	}
	h, _, callErr := procOpen.Call(uintptr(unsafe.Pointer(f)), 0, 0, flags)
	if h == 0 || h == ^uintptr(0) {
		return 0, callErr
	}
	return h, nil
}
