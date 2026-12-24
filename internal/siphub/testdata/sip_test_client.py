#!/usr/bin/env python3
import re
import socket
import struct
import time
import uuid
from types import SimpleNamespace
from urllib.request import HTTPDigestAuthHandler, HTTPPasswordMgrWithDefaultRealm

SERVER=("127.0.0.1",15060)

def token():return uuid.uuid4().hex

def parse(data):
 text=data.decode("utf-8","replace")
 header,_,body=text.partition("\r\n\r\n")
 lines=header.split("\r\n")
 fields={}
 for line in lines[1:]:
  key,_,value=line.partition(":")
  key=key.lower()
  if key=="www-authenticate" and "SHA-256" in fields.get(key,"").upper():
   continue
  fields[key]=value.strip()
 return lines[0],fields,body

def digest(username,password,method,uri,challenge):
 fields={}
 for key,quoted,bare in re.findall(r'(\w+)\s*=\s*(?:"([^"]*)"|([^,\s]+))',challenge):
  fields[key]=quoted or bare
 assert fields.get("algorithm","").upper()=="SHA-256",fields
 # RFC 8760 SIP authentication uses RFC 7616 Digest. Delegate the
 # challenge-response computation to the standard library; provide the SIP
 # Request-URI as selector instead of an HTTP path. No digest is stored.
 credentials=HTTPPasswordMgrWithDefaultRealm()
 lookup="http://127.0.0.1/"
 credentials.add_password(fields["realm"],lookup,username,password)
 request=SimpleNamespace(full_url=lookup,selector=uri,data=None,get_method=lambda:method)
 header=HTTPDigestAuthHandler(credentials).get_authorization(request,fields)
 assert header
 return "Digest "+header

class UA:
 def __init__(self,number,password):
  self.number=number
  self.password=password
  self.sock=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
  self.sock.bind(("127.0.0.1",0))
  self.sock.settimeout(6)
  self.rtp=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
  self.rtp.bind(("127.0.0.1",0))
  self.rtp.setblocking(False)
  self.addr=f"127.0.0.1:{self.sock.getsockname()[1]}"
  self.contact=f"<sip:{number}@{self.addr}>"
  self.tag=token()[:10]
 def close(self):self.sock.close();self.rtp.close()
 def send(self,head,headers,body=""):
  hdrs="\r\n".join(f"{k}: {v}" for k,v in headers.items())
  packet=f"{head}\r\n{hdrs}\r\nContent-Length: {len(body.encode())}\r\n\r\n{body}"
  self.sock.sendto(packet.encode(),SERVER)
 def request(self,method,uri,callid,cseq,from_,to,body="",auth="",branch=None):
  headers={"Via":f"SIP/2.0/UDP {self.addr};branch={branch or 'z9hG4bK'+token()};rport","Max-Forwards":"70","From":from_,"To":to,"Call-ID":callid,"CSeq":f"{cseq} {method}","Contact":self.contact,"User-Agent":"NasSimHub test fixture"}
  if body:headers["Content-Type"]="application/sdp"
  if auth:headers["Authorization"]=auth
  if method=="REGISTER":headers["Expires"]="120"
  self.send(f"{method} {uri} SIP/2.0",headers,body)
  return headers
 def recv(self):
  until=time.monotonic()+6
  while time.monotonic()<until:
   data,peer=self.sock.recvfrom(65535)
   assert peer==SERVER,peer
   msg=parse(data)
   if msg[0].startswith("OPTIONS "):
    self.respond(msg,200,"OK")
    continue
   return msg
  raise TimeoutError()
 def response(self,code):
  until=time.monotonic()+6
  while time.monotonic()<until:
   msg=self.recv()
   if msg[0].startswith("SIP/2.0 "):
    status=int(msg[0].split()[1])
    if status==code:return msg
    if status>=300:raise AssertionError(f"expected {code} got {status}")
  raise TimeoutError(f"response {code}")
 def respond(self,msg,code,reason,body="",to_tag=None):
  _,fields,_=msg
  to=fields["to"]
  if to_tag and ";tag=" not in to:to+=f";tag={to_tag}"
  headers={"Via":fields["via"],"From":fields["from"],"To":to,"Call-ID":fields["call-id"],"CSeq":fields["cseq"],"Contact":self.contact}
  if body:headers["Content-Type"]="application/sdp"
  self.send(f"SIP/2.0 {code} {reason}",headers,body)
 def register(self,expected=200):
  uri="sip:127.0.0.1:15060"
  callid=token()
  from_=f"<sip:{self.number}@127.0.0.1>;tag={self.tag}"
  to=f"<sip:{self.number}@127.0.0.1>"
  self.request("REGISTER",uri,callid,1,from_,to)
  challenge=self.response(401)[1]["www-authenticate"]
  self.request("REGISTER",uri,callid,2,from_,to,auth=digest(self.number,self.password,"REGISTER",uri,challenge))
  self.response(expected)
 def sdp(self):
  return f"v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=Fixture\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio {self.rtp.getsockname()[1]} RTP/AVP 0 101\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:101 telephone-event/8000\r\na=fmtp:101 0-16\r\na=sendrecv\r\na=ptime:20\r\n"
 def invite(self,number):
  uri=f"sip:{number}@127.0.0.1:15060"
  callid=token()
  from_=f"<sip:{self.number}@127.0.0.1>;tag={token()[:10]}"
  to=f"<sip:{number}@127.0.0.1>"
  first=self.request("INVITE",uri,callid,1,from_,to,self.sdp())
  challenge=self.response(401)
  self.request("ACK",uri,callid,1,from_,challenge[1]["to"],branch=first["Via"].split("branch=")[1].split(";")[0])
  self.request("INVITE",uri,callid,2,from_,to,self.sdp(),digest(self.number,self.password,"INVITE",uri,challenge[1]["www-authenticate"]))
  return callid,from_
 def ack(self,msg):
  fields=msg[1]
  uri=fields["contact"].strip("<>").split(";")[0]
  self.request("ACK",uri,fields["call-id"],int(fields["cseq"].split()[0]),fields["from"],fields["to"])
 def bye(self,msg):
  fields=msg[1]
  uri=fields["contact"].strip("<>").split(";")[0]
  self.request("BYE",uri,fields["call-id"],int(fields["cseq"].split()[0])+1,fields["from"],fields["to"])
 def receive_invite(self):
  while True:
   msg=self.recv()
   if msg[0].startswith("INVITE "):return msg
 def receive_method(self,method):
  while True:
   msg=self.recv()
   if msg[0].startswith(method+" "):return msg
 def rtp_target(self,msg):
  ip=re.search(r"c=IN IP4 ([\d.]+)",msg[2]).group(1)
  port=int(re.search(r"m=audio (\d+)",msg[2]).group(1))
  return ip,port

def audio(a,b,dest_a,dest_b):
 received_a=received_b=0
 for seq in range(40):
  for ua,dest,pattern,ssrc in [(a,dest_a,0x90,0x1234),(b,dest_b,0x32,0x5678)]:
   ua.rtp.sendto(struct.pack("!BBHII",0x80,0,seq,seq*160,ssrc)+bytes([pattern])*160,dest)
  time.sleep(.020)
  for ua,pattern in [(a,0x32),(b,0x90)]:
   while True:
    try:
     packet,peer=ua.rtp.recvfrom(2048)
     if len(packet)>=172 and packet[1]&0x7f==0 and packet[-100:]==bytes([pattern])*100:
      if ua==a:received_a+=1
      else:received_b+=1
    except BlockingIOError:break
 assert received_a>5 and received_b>5,(received_a,received_b)
 print("RTP two-way:",received_a,received_b,flush=True)

def main():
 a=UA("201","FixtureSip201Only2026")
 b=UA("202","FixtureSip202Only2026")
 bad=UA("201","WrongFixture2026")
 try:
  bad.register(401)
  a.register();b.register()
  print("SIP registration and bad password rejection passed",flush=True)
  a.invite("202")
  incoming=b.receive_invite()
  b.respond(incoming,180,"Ringing",to_tag=b.tag)
  b.respond(incoming,200,"OK",body=b.sdp(),to_tag=b.tag)
  ok=a.response(200)
  a.ack(ok)
  b.receive_method("ACK")
  print("Internal 201 -> 202 answered",flush=True)
  audio(a,b,a.rtp_target(ok),b.rtp_target(incoming))
  a.bye(ok)
  a.response(200)
  bye=b.receive_method("BYE")
  b.respond(bye,200,"OK")
  print("Internal call BYE completed",flush=True)
 finally:
  a.close();b.close();bad.close()

if __name__=="__main__":main()
