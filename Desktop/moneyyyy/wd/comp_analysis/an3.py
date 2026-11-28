import sys, collections
sys.path.insert(0, sys.argv[1]); import pc
st = pc.streams(sys.argv[2])
def dig(b):
    for k in range(256):
        d = bytes(x^k for x in b)
        if all(48<=c<=57 or c in b',-[]' for c in d): return k, d
    return None, b[:20].hex()
for key,(buf,tsm) in st.items():
    if key[3]!=8001: continue
    fr = pc.frames(buf,tsm); t0 = fr[0][0]
    others = [f for f in fr if f[1] not in (92,90009)]
    print('other cmds:', collections.Counter(f[1] for f in others))
    for f in fr[:40]:
        k,d = dig(f[4]) if f[1]==90009 else (None, (pc.xor_try(f[4])[:40] if f[1]==92 else f[4][:12].hex()))
        print('%7.2f cmd=%-6d appseq=%d tok=%s %s %s' % (f[0]-t0, f[1], f[2], f[4][:0].hex(), k, d))
    toks = collections.Counter()
    for ts,cmd,seq,L,body in fr: pass
    # token per frame
    p=0; tk=collections.Counter()
    while True:
        p = buf.find(pc.MAGIC, p)
        if p<0: break
        tk[(buf[p+8:p+40].hex()[:16], struct_cmd:=int.from_bytes(buf[p+40:p+44],'big') in (92,90009))]+=1; p+=8
    print('token prefixes (tok, is92/90009):', tk.most_common(6))
