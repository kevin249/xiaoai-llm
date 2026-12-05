package main

import (
 "bytes"
 "context"
 "crypto/aes"
 "crypto/cipher"
 "crypto/md5"
 "crypto/rand"
 "crypto/subtle"
 "encoding/binary"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "net"
 "os/exec"
 "strconv"
 "strings"
 "time"
)

// Use the speaker's own authenticated MIoT session. Never retry a speech or wake
// operation after an ambiguous timeout: the firmware may already have acted.
func (d *modelDialog) miot(kind,text string) error{
 host,_,e:=net.SplitHostPort(d.cfg.Listen);if e!=nil{return errors.New("device address")}
 tok,e:=hex.DecodeString(d.cfg.Token);if e!=nil||len(tok)!=16{return errors.New("device credential")}
 sock,e:=net.DialTimeout("udp4",net.JoinHostPort(host,"54321"),time.Second);if e!=nil{return errors.New("device transport")};defer sock.Close()
 sock.SetDeadline(time.Now().Add(2200*time.Millisecond));hello:=bytes.Repeat([]byte{255},32);copy(hello,[]byte{0x21,0x31,0,32});if _,e=sock.Write(hello);e!=nil{return errors.New("device hello")}
 buf:=make([]byte,8192);n,e:=sock.Read(buf);if e!=nil||n!=32||buf[0]!=0x21||buf[1]!=0x31{return errors.New("device unavailable")}
 did:=strconv.FormatUint(uint64(binary.BigEndian.Uint32(buf[8:12])),10);if did!=d.cfg.Device{return errors.New("device identity mismatch")}
 svc,say,wake:=5,1,2;if d.cfg.Model=="X08E"{svc,say,wake=7,3,1}
 action:=say;in:=[]string{text};if kind=="wake"{action=wake;if d.cfg.Model=="X08E"{in=[]string{}}}
 var seed [4]byte;if _,e=rand.Read(seed[:]);e!=nil{return e};id:=int(binary.BigEndian.Uint32(seed[:])%60000)+1
 packet,_:=json.Marshal(map[string]any{"id":id,"method":"action","params":map[string]any{"did":did,"siid":svc,"aiid":action,"in":in}})
 packet=append(packet,0);pad:=16-len(packet)%16;packet=append(packet,bytes.Repeat([]byte{byte(pad)},pad)...)
 key:=md5.Sum(tok);iv:=md5.Sum(append(append([]byte{},key[:]...),tok...));block,_:=aes.NewCipher(key[:]);cipher.NewCBCEncrypter(block,iv[:]).CryptBlocks(packet,packet)
 head:=append([]byte{},buf[:16]...);binary.BigEndian.PutUint16(head[2:4],uint16(len(packet)+32));clear(head[4:8])
 sum:=md5.Sum(bytes.Join([][]byte{head,tok,packet},nil));out:=bytes.Join([][]byte{head,sum[:],packet},nil)
 if _,e=sock.Write(out);e!=nil{return errors.New("device action transport")};n,e=sock.Read(buf)
 if e!=nil||n<=32||(n-32)%16!=0{return errors.New("device action unconfirmed")}
 sum=md5.Sum(bytes.Join([][]byte{buf[:16],tok,buf[32:n]},nil));if subtle.ConstantTimeCompare(sum[:],buf[16:32])!=1{return errors.New("device reply authentication")}
 enc:=buf[32:n];cipher.NewCBCDecrypter(block,iv[:]).CryptBlocks(enc,enc);pad=int(enc[len(enc)-1]);if pad<1||pad>16||!bytes.Equal(enc[len(enc)-pad:],bytes.Repeat([]byte{byte(pad)},pad)){return errors.New("device reply padding")}
 var response struct{ID int;Result struct{Code *int};Error json.RawMessage}
 if json.Unmarshal(bytes.TrimRight(enc[:len(enc)-pad],"\x00"),&response)!=nil||response.ID!=id||response.Result.Code==nil{return errors.New("device action reply")}
 if code:=*response.Result.Code;code!=0{return fmt.Errorf("device action code %d",code)}
 return nil
}
func(d *modelDialog) native(kind,text string)error{
 if d.cfg.Model!="S12A"{
  err:=d.miot(kind,text)
  if err==nil || kind!="say" || !strings.HasPrefix(err.Error(),"device action code "){return err}
  // The launcher also declares the native Xiaomi UBus text playback action.
  // Pass text as a JSON value and separate exec arguments, never as a shell command.
  payload,_:=json.Marshal(map[string]any{"tts_text":text,"show_ui":false})
  if strings.Contains(string(payload),"\\\\"){return errors.New("native TTS cannot preserve escaped text")}
  ctx,cancel:=context.WithTimeout(d.ctx,4*time.Second);defer cancel()
  out,e:=exec.CommandContext(ctx,"/system/bin/am","start","-a","com.xiaomi.micolauncher.UBUS","-n","com.xiaomi.micolauncher/.common.schema.SchemaActivity","--es","path","mibrain","--es","method","ai_tts_request","--es","payload",string(payload)).CombinedOutput()
  if e!=nil || bytes.Contains(out,[]byte("Error")) || bytes.Contains(out,[]byte("Exception")) {return errors.New("native text playback rejected")};return nil
 }
 method:="text_to_speech";args:=map[string]any{"text":text,"play":1}
 if kind=="wake" {
    ctx,cancel:=context.WithTimeout(d.ctx,4*time.Second)
    defer cancel()
    return exec.CommandContext(ctx,"/etc/init.d/pns","mic_open").Run()
 }
 payload,_:=json.Marshal(args);ctx,cancel:=context.WithTimeout(d.ctx,5*time.Second);defer cancel()
 out,e:=exec.CommandContext(ctx,"/bin/ubus","-t","4","call","mibrain",method,string(payload)).Output()
 if e!=nil{return errors.New("mibrain call unavailable")}
 var result struct{Code *int}
 if len(strings.TrimSpace(string(out)))!=0 && (json.Unmarshal(out,&result)!=nil || (result.Code!=nil&&*result.Code!=0)){return errors.New("mibrain rejected action")}
 return nil
}
