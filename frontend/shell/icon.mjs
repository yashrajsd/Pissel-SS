// Windows uses its own square tile, independent of the in-app wordmark.
import {writeFileSync} from "node:fs"
const rows = [
    "00111000",
    "01111110",
    "11000111",
    "11000111",
    "11111110",
    "11111000",
    "11000000",
    "11000000",
  ];
const sizes=[16,20,24,32,40,48,64,96,128,256]
const header=Buffer.alloc(6+16*sizes.length)
header.writeUInt16LE(1,2)
header.writeUInt16LE(sizes.length,4)
let offset=header.length
const frames=sizes.map((n,i)=>{
 const stride=4*Math.ceil(n/32)
 const mask=40+4*n*n
 const frame=Buffer.alloc(mask+stride*n)
 frame.writeUInt32LE(40,0)
 frame.writeUInt32LE(n,4)
 frame.writeUInt32LE(2*n,8)
 frame.writeUInt16LE(1,12)
 frame.writeUInt16LE(32,14)
 frame.writeUInt32LE(n*n*4,20)
 const radius=n*.23, pad=Math.round(n*.16)
 const cell=x=>Math.floor((x+.5-pad)*8/(n-2*pad))
 for(let y=0;y<n;y++)for(let x=0;x<n;x++){
   const dx=Math.max(0,Math.abs(x+.5-n/2)-n/2+radius)
   const dy=Math.max(0,Math.abs(y+.5-n/2)-n/2+radius)
   const alpha=Math.round(255*Math.min(1,Math.max(0,radius+.5-Math.hypot(dx,dy))))
   const bottom=n-y-1
   if(!alpha){frame[mask+bottom*stride+(x>>3)]|=128>>(x%8);continue}
   const white=rows[cell(y)]?.[cell(x)]==="1"
   frame.writeUInt32LE(alpha*0x1000000+(white?0xffffff:0xff5a00),40+4*(bottom*n+x))
 }
 const entry=6+i*16
 header[entry]=header[entry+1]=n%256
 header.writeUInt16LE(1,entry+4)
 header.writeUInt16LE(32,entry+6)
 header.writeUInt32LE(frame.length,entry+8)
 header.writeUInt32LE(offset,entry+12)
 offset+=frame.length
 return frame
})
writeFileSync(new URL("../src/pissel.ico",import.meta.url),Buffer.concat([header,...frames]))

