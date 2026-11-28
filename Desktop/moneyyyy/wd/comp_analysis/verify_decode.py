import sys, struct, zlib, re
sys.path.insert(0,'.'); import pc

def has_zlib(b):
    for k in range(min(8,len(b)-1)):
        if b[k]==0x78 and b[k+1] in (0x9c,0x01,0xda): return True
    return False

# 复刻新版 compParseStream 的锚点逻辑(流式:逐段喂,模拟 TCP 到达)
class Parser:
    def __init__(self): self.buf=b''; self.aligned=False; self.pages=0
    def feed(self, seg):
        self.buf += seg
        s=self.buf; i=0
        while i+8<=len(s):
            total=struct.unpack_from('>I',s,i)[0]+4
            cmd=struct.unpack_from('>I',s,i+4)[0]
            lenOK = 13<=total<=1<<21
            if not self.aligned and not(lenOK and cmd==92): i+=1; continue
            if self.aligned and not lenOK: self.aligned=False; i+=1; continue
            if cmd==92:
                if i+20>len(s): break
                if not has_zlib(s[i+16:i+20]): self.aligned=False; i+=1; continue
                self.aligned=True
            if i+total>len(s): break
            if cmd==92: self.pages+=1
            i+=total
        if i>0: self.buf=s[i:]

st=pc.streams(sys.argv[1])
# 取竞品入向流(server->client)
inbuf=None
for key,(buf,tsm) in st.items():
    if key[3]!=8001: inbuf=buf; break
print("入向流总字节:", len(inbuf))
# an2 口径:真实 92 页数(0x5c 扫描+zlib)
truth=0; i=0
while True:
    p=inbuf.find(b'\x00\x00\x00\x5c', i)
    if p<4: break
    L=struct.unpack_from('>I',inbuf,p-4)[0]
    if 9<L<500000 and inbuf[p+8]==3 and inbuf[p+13:p+15]==b'\x78\x9c': truth+=1; i=p+L
    else: i=p+4
print("真实 92 页数(an2 口径):", truth)

# 测:从不同"帧中间"偏移起 seed,分段喂(模拟 1452/段),看解出多少页
for off in [0,1,7,53,200,1000,1452]:
    P=Parser(); data=inbuf[off:]
    for j in range(0,len(data),1452): P.feed(data[j:j+1452])
    print(f"  seed 偏移={off:5d} → 解出页数={P.pages}")
