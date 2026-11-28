import sys, struct, collections
sys.path.insert(0, sys.argv[1]); import pc

MAGIC = pc.MAGIC  # 8 bytes 0000b05600002edf
st = pc.streams(sys.argv[2])

def full_frames(buf):
    """yield (cmd, appseq, ts, full_frame_bytes) for each app frame on an outbound stream."""
    i = 0
    while i + 12 <= len(buf):
        p = buf.find(MAGIC, i)
        if p < 4:
            break
        L = struct.unpack_from('>I', buf, p-4)[0]
        if not (0 < L < 5_000_000):
            i = p + 8; continue
        start = p - 4
        end = start + 4 + L
        if end > len(buf):
            break
        frame = buf[start:end]
        if len(frame) >= 57:
            cmd = struct.unpack_from('>I', frame, 44)[0]
            appseq = struct.unpack_from('>I', frame, 48)[0]
            ts = struct.unpack_from('>I', frame, 52)[0]
            yield cmd, appseq, ts, frame
        i = max(p + 8, end)

for key, (buf, tsm) in st.items():
    if key[3] != 8001:  # outbound only (dport 8001)
        continue
    frames = list(full_frames(buf))
    bycmd = collections.defaultdict(list)
    for cmd, aseq, ts, fr in frames:
        bycmd[cmd].append((aseq, ts, fr))
    print("conn", key, "cmd counts:", {c: len(v) for c, v in sorted(bycmd.items())})
    # take one 92 and one 90009, show full header bytes
    def show(cmd):
        if cmd not in bycmd:
            print(f"  no cmd={cmd}"); return None
        aseq, ts, fr = bycmd[cmd][0]
        print(f"  cmd={cmd} len={len(fr)} appseq={aseq} ts={ts}")
        print(f"    [0:4]len   {fr[0:4].hex(' ')}")
        print(f"    [4:12]MAGIC {fr[4:12].hex(' ')}")
        print(f"    [12:44]tok {fr[12:44].hex(' ')}")
        print(f"    [44:48]cmd {fr[44:48].hex(' ')}")
        print(f"    [48:52]seq {fr[48:52].hex(' ')}")
        print(f"    [52:56]ts  {fr[52:56].hex(' ')}")
        print(f"    [56]       {fr[56:57].hex(' ')}")
        print(f"    [57:]pay   {fr[57:57+40].hex(' ')}")
        return fr
    f92 = show(92)
    f009 = show(90009)
    if f92 and f009:
        # byte-diff the fixed header region [12:44] and [56]
        tok92, tok009 = f92[12:44], f009[12:44]
        diffs = [(12+i, tok92[i], tok009[i]) for i in range(32) if tok92[i] != tok009[i]]
        print("  TOKEN[12:44] 92-vs-90009 diffs:", diffs if diffs else "IDENTICAL")
        print("  byte[56] 92=%02x 90009=%02x %s" % (f92[56], f009[56], "SAME" if f92[56]==f009[56] else "DIFF"))
    # also compare two different 92 frames to see what varies between requests
    if 92 in bycmd and len(bycmd[92]) >= 2:
        a = bycmd[92][0][2]; b = bycmd[92][5 if len(bycmd[92])>5 else 1][2]
        n = min(len(a), len(b), 57)
        hdrdiff = [(i, a[i], b[i]) for i in range(n) if a[i] != b[i]]
        print("  two 92 headers[0:57] diffs (expect only len/appseq/ts):", hdrdiff)
    break
