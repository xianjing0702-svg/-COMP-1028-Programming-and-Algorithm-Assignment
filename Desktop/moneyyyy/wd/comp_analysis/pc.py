import struct, sys, zlib, re, collections

MAGIC = bytes.fromhex('0000b05600002edf')

def read_pcapng(fn):
    data = open(fn, 'rb').read()
    off = 0; tsres = {}; linktypes = {}; ifn = 0
    while off + 12 <= len(data):
        bt, bl = struct.unpack_from('<II', data, off)
        if bl < 12: break
        body = data[off+8: off+bl-4]
        if bt == 1:
            lt, = struct.unpack_from('<H', body, 0); linktypes[ifn] = lt; ifn += 1
        elif bt == 6:
            iid, th, tl, cap, orig = struct.unpack_from('<IIIII', body, 0)
            ts = ((th << 32) | tl) / 1e6
            yield ts, linktypes.get(iid, 1), body[20:20+cap]
        off += bl

def parse_ip(lt, pkt):
    if lt == 1:
        et, = struct.unpack_from('>H', pkt, 12); p = 14
        if et == 0x8100: et, = struct.unpack_from('>H', pkt, 16); p = 18
        if et != 0x0800: return None
        pkt = pkt[p:]
    if not pkt or pkt[0] >> 4 != 4: return None
    ihl = (pkt[0] & 15) * 4; tot, = struct.unpack_from('>H', pkt, 2)
    if pkt[9] != 6: return None
    src = '.'.join(map(str, pkt[12:16])); dst = '.'.join(map(str, pkt[16:20]))
    t = pkt[ihl:tot]
    sp, dp, seq = struct.unpack_from('>HHI', t, 0); doff = (t[12] >> 4) * 4
    return src, sp, dst, dp, seq, t[doff:]

def streams(fn):
    segs = collections.defaultdict(dict)  # key -> seq -> (ts, payload)
    for ts, lt, pkt in read_pcapng(fn):
        r = parse_ip(lt, pkt)
        if not r: continue
        src, sp, dst, dp, seq, pl = r
        if not pl or 8001 not in (sp, dp): continue
        key = (src, sp, dst, dp)
        if seq not in segs[key] or len(pl) > len(segs[key][seq][1]):
            segs[key][seq] = (ts, pl)
    out = {}
    for key, d in segs.items():
        buf = bytearray(); tsmap = []; nxt = None
        for seq in sorted(d):
            ts, pl = d[seq]
            if nxt is not None and seq < nxt:
                cut = nxt - seq
                if cut >= len(pl): continue
                pl = pl[cut:]; seq = nxt
            tsmap.append((len(buf), ts)); buf += pl; nxt = seq + len(pl)
        out[key] = (bytes(buf), tsmap)
    return out

def frames(buf, tsmap):
    i = 0; j = 0; res = []
    while i + 12 <= len(buf):
        p = buf.find(MAGIC, i)
        if p < 4: break
        L = struct.unpack_from('>I', buf, p-4)[0]
        while j + 1 < len(tsmap) and tsmap[j+1][0] <= p: j += 1
        ts = tsmap[j][1]
        hdr = buf[p+8:p+8+32+13]
        if len(hdr) < 45: break
        cmd, seq, t0 = struct.unpack_from('>III', hdr, 32)
        end = p - 4 + 4 + L if 0 < L < 5_000_000 else p + 8
        body = buf[p+8+45: end]
        res.append((ts, cmd, seq, L, body))
        i = max(p + 8, end)
    return res

def frames_in(buf, tsmap):
    i = 0; j = 0; res = []
    while i + 13 <= len(buf):
        L, cmd, msg = struct.unpack_from('>III', buf, i)
        if L < 9 or L > 5_000_000: break
        while j + 1 < len(tsmap) and tsmap[j+1][0] <= i: j += 1
        typ = buf[i+12]; body = buf[i+13:i+4+L]
        res.append((tsmap[j][1], cmd, msg, L, typ, body))
        i += 4 + L
    return res

def xor_try(body):
    if not body: return body
    k = body[0] ^ 0x5b
    return bytes(b ^ k for b in body)

if __name__ == '__main__':
    st = streams(sys.argv[1])
    ev = []
    for key, (buf, tsm) in st.items():
        out = key[3] == 8001
        if out:
            fr = frames(buf, tsm)
            cnt = collections.Counter(f[1] for f in fr)
            for ts, cmd, seq, L, body in fr:
                if cmd == 92:
                    txt = body if body[:1] == b'[' else xor_try(body)
                    ev.append((ts, key[1], 'OUT seq=%d len=%d %s' % (seq, L, txt[:60].decode('latin1'))))
        else:
            fr = frames_in(buf, tsm)
            cnt = collections.Counter(f[1] for f in fr)
            for ts, cmd, msg, L, typ, body in fr:
                if cmd != 92: continue
                try:
                    z = zlib.decompress(body[4:])
                    ids = [int(x) for x in re.findall(rb'"battle_id":(\d+)', z)]
                    info = 'n=%d min=%s max=%s raw=%d' % (len(ids), min(ids) if ids else '-', max(ids) if ids else '-', len(z))
                except Exception:
                    info = 'typ=%d undecoded %s' % (typ, body[:12].hex())
                ev.append((ts, key[3], 'IN  len=%d %s' % (L, info)))
        print(key, 'bytes', len(buf), 'frames', len(fr), 'top', cnt.most_common(10))
    print('---- 92 timeline (port, relative s)')
    ev.sort()
    t0 = ev[0][0] if ev else 0
    for ts, port, s in ev:
        print('%8.2f %5d %s' % (ts - t0, port, s))
