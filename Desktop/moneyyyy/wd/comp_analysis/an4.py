import sys, struct, collections
sys.path.insert(0, sys.argv[1]); import pc
rows=[]; seen=set()
for ts, lt, pkt in pc.read_pcapng(sys.argv[2]):
    if lt==1:
        if struct.unpack_from('>H',pkt,12)[0]!=0x0800: continue
        ip=pkt[14:]
    else: ip=pkt
    if not ip or ip[9]!=6: continue
    ihl=(ip[0]&15)*4; t=ip[ihl:]
    sp,dp,seq,ack=struct.unpack_from('>HHII',t,0); off=(t[12]>>4)*4
    pl=t[off:struct.unpack_from('>H',ip,2)[0]-ihl]
    if dp!=8001 or not pl: continue
    ipid=struct.unpack_from('>H',ip,4)[0]; ttl=ip[8]; win=struct.unpack_from('>H',t,14)[0]; flags=t[13]
    k=(seq,len(pl))
    if k in seen: continue
    seen.add(k)
    p=pl.find(pc.MAGIC); cmd=struct.unpack_from('>I',pl,p+40)[0] if p>=4 and len(pl)>=p+44 else -1
    nfr=pl.count(pc.MAGIC)
    rows.append((ts,ipid,ttl,win,flags,len(pl),cmd,nfr))
t0=rows[0][0]
c=collections.Counter((r[6] if r[7]==1 else 'multi', r[2]) for r in rows)
print('cmd/ttl counts:', c.most_common(12))
for r in rows[20:60]: print('%7.2f ipid=%5d ttl=%d win=%d fl=%02x len=%d cmd=%d nfr=%d'%(((r[0]-t0),)+tuple(r[1:])))
