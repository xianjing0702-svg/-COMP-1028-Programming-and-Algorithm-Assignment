import sys, struct, zlib, re
sys.path.insert(0, '.'); import pc
st = pc.streams(sys.argv[1])

def dig(b):  # 暴力找 xor key 使 body 全为数字/标点
    for k in range(256):
        d = bytes(x^k for x in b)
        if d and all(48<=c<=57 or c in b',-[]' for c in d): return d
    return None

out_events=[]; in_events=[]
for key,(buf,tsm) in st.items():
    if key[3]==8001:
        fr = pc.frames(buf,tsm)
        for ts,cmd,seq,L,body in fr:
            if cmd==90009:
                d = dig(body)
                out_events.append((ts,'ACK90009',seq, d.decode() if d else body[:12].hex()))
            elif cmd==92:
                b = body if body[:1]==b'[' else pc.xor_try(body)
                mc = re.search(rb'-1\],(\d+),0\]', b)
                out_events.append((ts,'92req',seq, mc.group(1).decode() if mc else '?'))
    else:
        i=0; j=0
        while True:
            p = buf.find(b'\x00\x00\x00\x5c', i)
            if p<4: break
            L = struct.unpack_from('>I', buf, p-4)[0]
            msgid = struct.unpack_from('>I', buf, p+4)[0]
            if 9 < L < 500000 and buf[p+8]==3 and buf[p+13:p+15]==b'\x78\x9c':
                while j+1 < len(tsm) and tsm[j+1][0] <= p: j+=1
                try:
                    z = zlib.decompress(buf[p+13:p+L])
                except Exception:
                    in_events.append((tsm[j][1],"PAGE",msgid,"partial")); i=p+L; continue
                ids=[int(x) for x in re.findall(rb'"battle_id":(\d+)', z)]
                in_events.append((tsm[j][1],'PAGE',msgid,'n=%d min=%d'%(len(ids),min(ids) if ids else 0)))
                i = p+L
            else: i = p+4

allev = sorted(out_events+in_events, key=lambda e:e[0])
t0=allev[0][0]
for e in allev[:40]:
    print('%7.2f'%(e[0]-t0), '%-9s'%e[1], 'id=%s'%str(e[2]), *e[3:])
