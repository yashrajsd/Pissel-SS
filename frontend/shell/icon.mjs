// Use the same Jelly artwork as the app, including the small Windows tray sizes.
import { execFileSync } from "node:child_process"
import { fileURLToPath } from "node:url"
import { writeFileSync } from "node:fs"
const sizes=[16,20,24,32,40,48,64,96,128,256]
const pixels=execFileSync("go",["run","icon.go",...sizes.map(String)],{
  cwd:fileURLToPath(new URL(".",import.meta.url))
})
let pixelOffset=0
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
 for(let y=0;y<n;y++)for(let x=0;x<n;x++){
   const bottom=n-y-1
   const argb=pixels.readUInt32LE(pixelOffset)
   pixelOffset+=4
   if(!(argb>>>24))frame[mask+bottom*stride+(x>>3)]|=128>>(x%8)
   frame.writeUInt32LE(argb,40+4*(bottom*n+x))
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

