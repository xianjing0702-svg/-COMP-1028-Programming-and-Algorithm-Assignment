import sys, struct, zlib, re
sys.path.insert(0, '.'); import pc
st = pc.streams(sys.argv[1])

# 出向帧: 用 pc.frames (MAGIC-based). 提取 90009 的 msgID(xor后数字串) 和 appseq
# 入向帧: 扫 00 00 00 5c (cmd92) 帧头, 取 msgID = [p+4:p+8]
out_events=[]  # (ts, '90009', appseq, msgid_str)
in_events=[]   # (ts, '92page', msgid_int, n, min, max)

for key,(buf,tsm) in st.items():
    if key[3]==8001:  # outbound client->server
        fr = pc.frames(buf,tsm)
        for ts,cmd,seq,L,body in fr:
            if cmd==90009:
                d = pc.xor_try(body)   # 90009 body 是 msgID 数字串(可能带[前缀)
                m = re.search(rb'(\d{6,})', d)
                out_events.append((ts,'90009',seq, m.group(1).decode() if m else d[:16].hex()))
            elif cmd==92:
                b = body if body[:1]==b'[' else pc.xor_try(body)
                mc = re.search(rb'-1\],(\d+),0\]', b)
                out_events.append((ts,'92req',seq, mc.group(1).decode() if mc else '?'))
    else:  # inbound server->client
        i=0; j=0
        while True:
            p = buf.find(b'\x00\x00\x00\x5c', i)
            if p<4: break
            L = struct.unpack_from('>I', buf, p-4)[0]
            msgid = struct.unpack_from('>I', buf, p+4)[0]   # [p+4:p+8]
            if 9 < L < 500000 and buf[p+8]==3 and buf[p+13:p+15]==b'\x78\x9c':
                while j+1 < len(tsm) and tsm[j+1][0] <= p: j+=1
                try:
                    z = zlib.decompress(buf[p+13:p+L])
                    ids=[int(x) for x in re.findall(rb'"battle_id":(\d+)', z)]
                    in_events.append((tsm[j][1],'92page',msgid,len(ids),min(ids) if ids else 0,max(ids) if ids else 0))
                except Exception:
                    in_events.append((tsm[j][1],'92page',msgid,-1,0,0))
                i = p+L
            else: i = p+4

allev = sorted(out_events+in_events, key=lambda e:e[0])
t0=allev[0][0]
for e in allev[:50]:
    print('%7.2f'%(e[0]-t0), e[1], 'msgid/appseq=%s'%str(e[2]), *e[3:])
