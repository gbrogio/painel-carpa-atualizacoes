import struct, sys, os, re
f=sys.argv[1]; out=sys.argv[2]
d=open(f,'rb').read()
pe=struct.unpack_from('<I',d,0x3c)[0]
nsec=struct.unpack_from('<H',d,pe+6)[0]; optsz=struct.unpack_from('<H',d,pe+20)[0]
opt=pe+24; base=struct.unpack_from('<Q',d,opt+24)[0]
secs=[]
for i in range(nsec):
    o=opt+optsz+i*40
    va,=struct.unpack_from('<I',d,o+12); rsz,=struct.unpack_from('<I',d,o+16); raw,=struct.unpack_from('<I',d,o+20)
    secs.append((va,rsz,raw))
def off2va(x):
    for va,rsz,raw in secs:
        if raw<=x<raw+rsz: return base+va+(x-raw)
def va2off(v):
    for va,rsz,raw in secs:
        if base+va<=v<base+va+rsz: return raw+(v-base-va)
# scan for file structs: name ptr,len, data ptr,len, hash16 ; name starts with 'arquivos'
n=0
for m in re.finditer(rb'arquivos', d):
    pass
# brute: walk 8-aligned positions looking for (ptr,len) where target startswith b'arquivos'
cnt=0
for pos in range(0, len(d)-48, 8):
    p,l=struct.unpack_from('<QQ',d,pos)
    if not (0<l<200) or p<base or p>base+0x10000000: continue
    o=va2off(p)
    if o is None or d[o:o+9]!=b'arquivos/': continue
    name=d[o:o+l].decode('utf-8','replace')
    dp,dl=struct.unpack_from('<QQ',d,pos+16)
    if name.endswith('/'):
        continue
    do=va2off(dp) if dp else None
    if do is None and dl: continue
    data=d[do:do+dl] if dl else b''
    path=os.path.join(out,name)
    os.makedirs(os.path.dirname(path),exist_ok=True)
    if not os.path.exists(path) or os.path.getsize(path)!=len(data):
        open(path,'wb').write(data); cnt+=1
print('extraidos',cnt)
