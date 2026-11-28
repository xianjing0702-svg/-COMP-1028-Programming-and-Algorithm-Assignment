import sys, struct
sys.path.insert(0,'.'); import pc
def has_zlib(b):
    for k in range(min(8,len(b)-1)):
        if b[k]==0x78 and b[k+1] in (0x9c,0x01,0xda): return True
    return False
# 复刻旧版 compParseStream
class Old:
    def __init__(self): self.buf=b''; self.pages=0
    def feed(self, seg):
        self.buf+=seg; s=self.buf; i=0
        while i+8<=len(s):
            total=struct.unpack_from('>I',s,i)[0]+4
            cmd=struct.unpack_from('>I',s,i+4)[0]
            if total<13 or total>1<<21: i+=1; continue
            if i+total>len(s): break   # ← 旧逻辑的卡死点
            ok=True
            if cmd==92: ok=has_zlib(s[i+16:i+total])
            elif i+total+8<=len(s):
                nt=struct.unpack_from('>I',s,i+total)[0]+4; ok=13<=nt<=1<<21
            if not ok: i+=1; continue
            if cmd==92: self.pages+=1
            i+=total
        if i>0: self.buf=s[i:]
st=pc.streams(sys.argv[1])
inbuf=[buf for key,(buf,tsm) in st.items() if key[3]!=8001][0]
print("旧逻辑(对照),分段喂:")
for off in [0,1,7,53,200]:
    O=Old(); data=inbuf[off:]
    for j in range(0,len(data),1452): O.feed(data[j:j+1452])
    print(f"  seed 偏移={off:5d} → 解出页数={O.pages}")
