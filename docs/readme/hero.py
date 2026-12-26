# Draws hero-light.svg and hero-dark.svg, the animated top of the README. The text is outlines of Inter, so it looks the
# same everywhere. Needs fonttools and brotli, and InterVariable.woff2 from https://rsms.me/inter:
#   python3 docs/readme/hero.py InterVariable.woff2
import math,os,sys
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont as inst
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
F=inst(TTFont(sys.argv[1]),{'wght':600,'opsz':32})
gs,cm,U=F.getGlyphSet(),F.getBestCmap(),F['head'].unitsPerEm
W,H=838,300; SIZE=44; TR=-0.02*SIZE; LX=16; CX,CY,R=636,150,50
SAYS=[["Find me this band","on Apple Music"],["Add these items","to my grocery list"],["Remind me to","water this plant"]]
SEG=5.4; T=SEG*len(SAYS)
def word(w,x,y):
    k=SIZE/U; p=SVGPathPen(gs,ntos=lambda v:f'{v:.1f}'.rstrip('0').rstrip('.')); x0=x
    for ch in w:
        g=cm[ord(ch)]; gs[g].draw(TransformPen(p,(k,0,0,-k,x,y))); x+=F['hmtx'][g][0]*k+TR
    return p.getCommands(),x0,x-TR
SP=F['hmtx'][cm[32]][0]*SIZE/U+TR
pc=lambda t:f'{100*(t%T if t<T else T)/T:.3f}%'
css=[];texts=[];beats=[];n=0
for s,lines in enumerate(SAYS):
    t0=s*SEG; i=0; ghosts='';flies=''
    for l,line in enumerate(lines):
        x=LX
        for w in line.split():
            y=143+l*52; d,x0,x1=word(w,x,y); x=x1+SP
            hit=t0+1.25+i*0.27; beats.append(hit); a=hit-0.55; mx,my=(x0+x1)/2,y-15; dx,dy=CX-mx,CY-my
            ghosts+=f'<path d="{d}"/>'
            fr=[]
            for q in range(0,9):
                p=q/8; e=p*p*(3-2*p)
                fr.append(f'{pc(a+0.55*p)}{{transform:translate({dx*e:.1f}px,{dy*e-46*math.sin(math.pi*p):.1f}px) scale({1-0.72*e:.3f});opacity:{1-max(0,(p-0.75)/0.25):.2f};fill:var(--live)}}')
            start='' if s==0 else f'0%,{pc(t0)}{{opacity:0;fill:var(--ink)}}'
            first=f'0%{{opacity:0;fill:var(--ink)}}' if s==0 else ''
            css.append(f'@keyframes w{n}{{{start}{first}{pc(t0+0.35)},{pc(a-0.12)}{{opacity:1;fill:var(--ink);transform:none}}{"".join(fr)}{pc(a+0.56)},100%{{opacity:0;transform:none;fill:var(--ink)}}}}')
            flies+=f'<path class="w" style="animation-name:w{n};transform-origin:{mx:.1f}px {my:.1f}px" d="{d}"/>'
            n+=1;i+=1
    end=t0+SEG
    k0='0%' if s==0 else f'0%,{pc(t0)}'
    css.append(f'@keyframes g{s}{{{k0}{{opacity:0}}{pc(t0+0.35)},{pc(end-0.35)}{{opacity:1}}{"100%" if end>=T else pc(end)+",100%"}{{opacity:0}}}}')
    texts.append(f'<g class="g" style="animation-name:g{s}{"" if s==0 else ";opacity:0"}">{ghosts}</g><g{"" if s==0 else " class=\"later\""}>{flies}</g>')
# The swipe: down to the left, in an arc up to the right, and back. The rings follow the disk with a delay.
def pos(u):
    # u 0..1; closed smooth path
    a=2*math.pi*(u*u*(3-2*u)); return -118*math.sin(a), 56*math.sin(a)-18*(1-math.cos(a))
swipe=[]
for s in range(len(SAYS)):
    b=s*SEG+3.25; N=24
    for q in range(N+1):
        x,y=pos(q/N); swipe.append((b+1.55*q/N,x,y))
css.append('@keyframes m{0%{transform:none}'+''.join(f'{pc(t)}{{transform:translate({x:.1f}px,{y:.1f}px)}}' for t,x,y in swipe)+'100%{transform:none}}')
RING=[(0xFF,0x9A,0x2E),(0xFF,0x64,0x40),(0xA8,0x74,0xEC),(0x3F,0x74,0xFF)]
def ring(u):
    f=min(2.999,u*3);i=int(f);return '#%02X%02X%02X'%tuple(round(a+(b-a)*(f-i)) for a,b in zip(RING[i],RING[i+1]))
K=12; rings=''
for i in range(K,0,-1):
    u=(i-1)/(K-1); amp=i*0.105
    kf='0%{transform:scale(1)}'
    for s in range(len(SAYS)):
        bs=[b for b in beats if s*SEG<=b<(s+1)*SEG]
        kf+=f'{pc(bs[0]-0.12)}{{transform:scale(1)}}'
        for j,b in enumerate(bs):
            kf+=f'{pc(b+0.03)}{{transform:scale({1+amp*(1 if j%2 else .82):.3f})}}'
            if j<len(bs)-1: kf+=f'{pc(b+0.17)}{{transform:scale({1+amp*0.62:.3f})}}'
        kf+=f'{pc(bs[-1]+0.75)}{{transform:scale(1)}}'
    css.append(f'@keyframes r{i}{{{kf}100%{{transform:scale(1)}}}}')
    # Without motion, the rings trail the disk as in the app icon.
    a=math.pi*i/K*0.9; rx,ry=-150*(i/K), 62*math.sin(a)
    rings+=f'<g class="m" style="animation-delay:{i*0.042-T:.3f}s;transform:translate({rx:.1f}px,{ry:.1f}px)"><circle class="r" style="animation-name:r{i}" cx="{CX}" cy="{CY}" r="{R-1}" stroke="{ring(u)}" opacity="{0.85-0.6*u:.2f}"/></g>'
DISK="C6E2FF AED0FF 93BAFF 9FA0F7 CC88C7 FA726E FF6E37 FF822F FF9638".split()
defs='<linearGradient id="d" x1=".13" y1=".886" x2=".814" y2=".157">'+''.join(f'<stop offset="{i/8}" stop-color="#{c}"/>' for i,c in enumerate(DISK))+'</linearGradient><radialGradient id="l" cx=".87" cy=".1" r=".54">'+''.join(f'<stop offset="{i/4}" stop-color="#FFC252" stop-opacity="{o}"/>' for i,o in enumerate([.85,.731,.425,.119,0]))+'</radialGradient>'
base=f'''.g,.w,.m,.r{{animation-duration:{T}s;animation-iteration-count:infinite;animation-timing-function:linear}}
.g{{fill:var(--dim)}}.w{{fill:var(--ink)}}.m{{animation-name:m}}.r{{fill:none;stroke-width:1.75;transform-origin:{CX}px {CY}px;animation-timing-function:ease-out}}.later{{opacity:1}}
@media (prefers-reduced-motion:reduce){{.g,.w,.m,.r{{animation:none}}.later{{display:none}}}}'''
style=base+'\n'+'\n'.join(css)
body=f'<defs>{defs}</defs>{"".join(texts)}{rings}<g class="m"><circle cx="{CX}" cy="{CY}" r="{R}" fill="url(#d)"/><circle cx="{CX}" cy="{CY}" r="{R}" fill="url(#l)"/></g>'
ALT='Requests, such as “Find me this band on Apple Music”, fly word by word into the Airswipe disk, which then swipes'
for name,ink,dim,live in (('light','#0D1B20','#A9B5B9','#F2481B'),('dark','#EAF1F1','#4A5A60','#FF6A3D')):
    open(os.path.join(os.path.dirname(os.path.abspath(__file__)),f'hero-{name}.svg'),'w').write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}" role="img" aria-label="{ALT}"><style>svg{{--ink:{ink};--dim:{dim};--live:{live}}}\n{style}</style>{body}</svg>\n')
