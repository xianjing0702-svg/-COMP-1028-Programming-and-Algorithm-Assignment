import sys, struct, zlib, re, collections
sys.path.insert(0, '.'); import pc
st = pc.streams(sys.argv[1])
for key,(buf,tsm) in st.items():
    if key[3]==8001: continue  # 只看入向 server->client
    print('inbound stream', key, 'bytes', len(buf))
    # 先用 an2 的方式找第一个 92 帧作锚点
    anchor=None
    i=0
    while True:
        p=buf.find(b'\x00\x00\x00\x5c', i)
        if p<4: break
        L=struct.unpack_from('>I',buf,p-4)[0]
        if 9<L<500000 and buf[p+8]==3 and buf[p+13:p+15]==b'\x78\x9c':
            anchor=p-4; break
        i=p+4
    if anchor is None:
        print('  no anchor'); continue
    # 从锚点连续向前走: [4B len][4B cmd][4B msgid][1B typ][body], 下一帧 = pos+4+len
    cmds=collections.Counter(); small=[]
    pos=anchor
    while pos+12<=len(buf):
        L,cmd,msgid=struct.unpack_from('>III',buf,pos)
        if L<5 or L>500000: 
            break
        typ=buf[pos+12] if pos+12<len(buf) else -1
        total=4+L
        frame=buf[pos:pos+total]
        cmds[cmd]+=1
        if total<=40:
            small.append((cmd,total,typ,frame.hex()))
        pos+=total
    print('  inbound cmds:', cmds.most_common(12))
    print('  small frames (<=40B):', len(small))
    for cmd,total,typ,hx in small[:20]:
        print('    cmd=%d len=%d typ=%d  %s'%(cmd,total,typ,hx))
