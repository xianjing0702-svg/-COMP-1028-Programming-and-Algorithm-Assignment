import sys, struct
sys.path.insert(0,'.'); import pc
def has_zlib(b):
    for k in range(min(8,len(b)-1)):
        if b[k]==0x78 and b[k+1] in (0x9c,0x01,0xda): return True
    return False
U=1<<32
class Dec:
    def __init__(self, prepend):
        self.prepend=prepend; self.exp=None; self.stream=b''; self.buf={}; self.aligned=False; self.pages=0
    def feed(self, seq, p):
        if not p: return
        if self.exp is None: self.exp=seq
        d=((seq-self.exp+ (1<<31))%U)-(1<<31)  # signed
        if d==0:
            self.stream+=p; self.exp=(self.exp+len(p))%U
        elif d>0:
            if d<=4<<20: self.buf.setdefault(seq,p)
        else:
            skip=-d
            if skip<len(p):
                self.stream+=p[skip:]; self.exp=(self.exp+len(p)-skip)%U
            else:
                if self.prepend and not self.aligned and len(self.stream)>0:
                    streamStart=(self.exp-len(self.stream))%U
                    end=(seq+len(p))%U
                    def s32(x): return ((x+(1<<31))%U)-(1<<31)
                    if s32(end-streamStart)>=0 and s32(seq-streamStart)<0:
                        take=(streamStart-seq)%U
                        if 0<take<=len(p): self.stream=p[:take]+self.stream
                return
        while self.exp in self.buf:
            seg=self.buf.pop(self.exp); self.stream+=seg; self.exp=(self.exp+len(seg))%U
        self.parse()
    def parse(self):
        s=self.stream; i=0
        while i+8<=len(s):
            total=struct.unpack_from('>I',s,i)[0]+4; cmd=struct.unpack_from('>I',s,i+4)[0]
            lenOK=13<=total<=1<<21
            if not self.aligned and not(lenOK and cmd==92): i+=1; continue
            if self.aligned and not lenOK: self.aligned=False; i+=1; continue
            if cmd==92:
                if i+20>len(s): break
                if not has_zlib(s[i+16:i+20]): self.aligned=False; i+=1; continue
                self.aligned=True
            if i+total>len(s): break
            if cmd==92: self.pages+=1
            i+=total
        if i>0: self.stream=s[i:]

st=pc.streams(sys.argv[1])
inbuf=[buf for key,(buf,tsm) in st.items() if key[3]!=8001][0]
# 切成 1452 段(synthetic seq=offset),模拟乱序:每 6 段为一组,把该组首段延到组末尾送
segs=[(off,inbuf[off:off+1452]) for off in range(0,len(inbuf),1452)]
def delivery_reorder(segs, group=6):
    out=[]
    for g in range(0,len(segs),group):
        blk=segs[g:g+group]
        if len(blk)>=2: blk=blk[1:]+[blk[0]]  # 首段延到末尾(模拟首段迟到)
        out+=blk
    return out
ordered=segs
reordered=delivery_reorder(segs)
for name,order in [("顺序到达",ordered),("首段乱序迟到",reordered)]:
    for prep in [False,True]:
        D=Dec(prep)
        for seq,p in order: D.feed(seq,p)
        print(f"  {name:10s} prepend={str(prep):5s} → 解出页数={D.pages}")
