import sys, struct, collections
sys.path.insert(0, sys.argv[1]); import pc
st = pc.streams(sys.argv[2])
for key,(buf,tsm) in st.items():
    if key[3]!=8001: continue
    fr = pc.frames(buf,tsm)
    p=0; hdrs=[]
    while True:
        p = buf.find(pc.MAGIC, p)
        if p<0: break
        cmd,seq,ts = struct.unpack_from('>III', buf, p+40); flag=buf[p+52]
        hdrs.append((cmd,seq,ts,flag)); p+=8
    d=collections.Counter(); prev=None
    for h in hdrs[20:]:
        if prev: d[(prev[0], h[0], h[2]-prev[2])]+=1
        prev=h
    print('flag values', collections.Counter(h[3] for h in hdrs))
    print('ts delta by (prev cmd,cmd):', sorted(d.items(), key=lambda x:-x[1])[:14])
    for h in hdrs[18:30]: print(h)
