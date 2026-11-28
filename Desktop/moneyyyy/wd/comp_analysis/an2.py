import sys, struct, zlib, re, collections
sys.path.insert(0, sys.argv[1]); import pc
st = pc.streams(sys.argv[2])
ev = []
for key,(buf,tsm) in st.items():
    if key[3]==8001:
        fr = pc.frames(buf,tsm)
        plain = sum(1 for f in fr if f[1]==92 and f[4][:1]==b'[')
        print('92 plain', plain, 'xor', sum(1 for f in fr if f[1]==92)-plain)
        for ts,cmd,seq,L,body in fr:
            if cmd in (92,90009):
                b = body if body[:1] in (b'[',b'{') else pc.xor_try(body)
                ev.append((ts,'OUT',cmd,seq,b[:50]))
        ex = [f for f in fr if f[1]==90009][:3]
        for f in ex: print('90009 raw', f[4][:40].hex(' '), '| xor->', pc.xor_try(f[4])[:40])
        ex = [f for f in fr if f[1]==92][:2]
        for f in ex: print('92 raw', f[4][:40].hex(' '))
    else:
        # resync inbound: scan for plausible header with cmd 92 and zlib
        i=0; j=0; n=0
        while True:
            p = buf.find(b'\x00\x00\x00\x5c', i)
            if p < 4: break
            L = struct.unpack_from('>I', buf, p-4)[0]
            body = buf[p+9:p+L]
            if 9 < L < 500000 and buf[p+8]==3 and body[4:6]==b'\x78\x9c':
                while j+1 < len(tsm) and tsm[j+1][0] <= p: j+=1
                try:
                    z = zlib.decompress(body[4:])
                    ids=[int(x) for x in re.findall(rb'"battle_id":(\d+)', z)]
                    ev.append((tsm[j][1],'IN',92,len(ids),(min(ids) if ids else 0, max(ids) if ids else 0)))
                except Exception as e:
                    ev.append((tsm[j][1],'IN',92,-1,'partial'))
                n+=1; i = p+L
            else: i = p+4
        print('inbound 92 found', n, 'stream bytes', len(buf))
ev.sort(key=lambda e:e[0]); t0=ev[0][0]
for e in ev[:70]: print('%7.2f'%(e[0]-t0), *e[1:])
