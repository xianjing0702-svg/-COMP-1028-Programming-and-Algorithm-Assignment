import sys, struct
sys.path.insert(0,'.'); import pc
def has_zlib(b):
    for k in range(min(8,len(b)-1)):
        if b[k]==0x78 and b[k+1] in (0x9c,0x01,0xda): return True
    return False
U=1<<32
def s32(x): return ((x+(1<<31))%U)-(1<<31)
class Dec:
    def __init__(self, prepend): self.prepend=prepend; self.reset()
    def reset(self): self.exp=None; self.stream=b''; self.buf={}; self.aligned=False
    def feed(self, seq, p):   # == compFeedInbound
        if not p: return
        if self.exp is None: self.exp=seq
        d=s32(seq-self.exp)
        if d==0: self.stream+=p; self.exp=(self.exp+len(p))%U
        elif d>0:
            if d<=4<<20: self.buf.setdefault(seq,p)
            return
        else:
            skip=-d
            if skip<len(p): self.stream+=p[skip:]; self.exp=(self.exp+len(p)-skip)%U
            else:
                if self.prepend and not self.aligned and len(self.stream)>0:
                    streamStart=(self.exp-len(self.stream))%U; end=(seq+len(p))%U
                    if s32(end-streamStart)>=0 and s32(seq-streamStart)<0:
                        take=(streamStart-seq)%U
                        if 0<take<=len(p): self.stream=p[:take]+self.stream
                return
        while self.exp in self.buf:
            seg=self.buf.pop(self.exp); self.stream+=seg; self.exp=(self.exp+len(seg))%U
    def parse(self):          # == compParseStream(consumed 版),返回本次新解出页数
        s=self.stream; i=0; n=0; consumed=0
        while i+8<=len(s):
            total=struct.unpack_from('>I',s,i)[0]+4; cmd=struct.unpack_from('>I',s,i+4)[0]
            lenOK=13<=total<=1<<21
            if not self.aligned and not(lenOK and cmd==92): i+=1; continue
            if self.aligned and not lenOK: self.aligned=False; i+=1; continue
            if cmd==92:
                if i+20>len(s): break
                if not has_zlib(s[i+16:i+20]): self.aligned=False; i+=1; continue
                if not self.aligned: consumed=i
                self.aligned=True
            if i+total>len(s): break
            if cmd==92: n+=1
            i+=total; consumed=i
        if consumed>0: self.stream=s[consumed:]
        elif (not self.aligned) and len(s)>512*1024: self.stream=s[len(s)-64*1024:]
        return n
st=pc.streams(sys.argv[1])
inbuf=[buf for key,(buf,tsm) in st.items() if key[3]!=8001][0]
bounds=[]; i=0
while True:
    p=inbuf.find(b'\x00\x00\x00\x5c', i)
    if p<4: break
    L=struct.unpack_from('>I',inbuf,p-4)[0]
    if 9<L<500000 and inbuf[p+8]==3 and inbuf[p+13:p+15]==b'\x78\x9c': bounds.append((p-4,p-4+4+L)); i=p+L
    else: i=p+4
print("页数(真值):", len(bounds))
for reorder in [False,True]:
    for prep in [False,True]:
        total=0
        for (a,b) in bounds[:200]:
            D=Dec(prep)  # 每连接新建(=relock 重置)
            page=inbuf[a:b]
            segs=[(a+off,page[off:off+1452]) for off in range(0,len(page),1452)]
            if reorder and len(segs)>=2: segs=segs[1:]+[segs[0]]
            for seq,pp in segs:
                D.feed(seq,pp); total+=D.parse()   # 每段后 parse(模拟 compInbound)
        print(f"  {'首段迟到' if reorder else '顺序到达':8s} prepend={str(prep):5s} → 200 连接共解出 {total} 页")
