//go:build ignore

// Render tightly framed, straight-alpha BGRA pixels for the Windows icon writer.
package main

import (
 "image/color"
 "os"
 "strconv"

 "github.com/yashrajsd/pissel/internal/jelly"
)

func main() {
 for _,arg:=range os.Args[1:] {
  size,err:=strconv.Atoi(arg)
  if err!=nil || size<1 || size>256 { panic("invalid icon size") }
  pad:=size/10
  img:=jelly.Render(jelly.Style{},"general","curious",false,size+2*pad)
  pixels:=make([]byte,0,size*size*4)
  for y:=pad;y<pad+size;y++{
   for x:=pad;x<pad+size;x++{
    c:=color.NRGBAModel.Convert(img.RGBAAt(x,y)).(color.NRGBA)
    pixels=append(pixels,c.B,c.G,c.R,c.A)
   }
  }
  if _,err:=os.Stdout.Write(pixels);err!=nil{panic(err)}
 }
}
