#!/usr/bin/env python3
from sip_test_client import UA
import os
import pathlib
import struct
import sys
import time

def decode(code):
 v=(~code)&255
 sample=(((v&15)<<3)+132)<<((v>>4)&7)
 sample-=132
 return -sample if v&128 else sample

def serial(ua,step=160):
 seq=getattr(ua,"media_seq",0)
 stamp=getattr(ua,"media_stamp",0)
 ua.media_seq=(seq+1)&65535
 ua.media_stamp=stamp+step
 return seq,stamp

def exchange(legs):
 # Never count queued audio from the previous bridge as post-transfer audio.
 for ua,_,_ in legs:
  while True:
   try:ua.rtp.recvfrom(2048)
   except BlockingIOError:break
 received=[0]*len(legs)
 for seq in range(50):
  for index,(ua,remote,expected) in enumerate(legs):
   n,stamp=serial(ua)
   ua.rtp.sendto(struct.pack("!BBHII",128,0,n,stamp,0x123456+index)+bytes([0x90])*160,remote)
  time.sleep(.020)
  for index,(ua,remote,expected) in enumerate(legs):
   while True:
    try:
     packet,peer=ua.rtp.recvfrom(2048)
     if len(packet)>=172 and (packet[1]&127)==0 and abs(decode(packet[-10])-expected)<200:received[index]+=1
    except BlockingIOError:break
 assert all(count>5 for count in received),received
 print("SIP-to-PCM two-way media:",received,flush=True)

def outbound(phones):
 legs=[]
 for ua,number,expected in phones:ua.invite(number)
 for ua,number,expected in phones:
  ok=ua.response(200)
  ua.ack(ok)
  legs.append((ua,ok,expected))
 exchange([(ua,ua.rtp_target(ok),expected) for ua,ok,expected in legs])
 for ua,ok,_ in legs:ua.bye(ok)
 for ua,_,_ in legs:ua.response(200)
 time.sleep(.5)

def transfer(ua,remote,target):
 digits=target if target in ["#","*"] else "**"+target+"#"
 # RFC 4733 telephone events over the caller's established RTP session.
 for char in digits:
  digit="0123456789*#".index(char)
  stamp=getattr(ua,"media_stamp",0)
  for step in range(8):
   seq,_=serial(ua,250)
   header=struct.pack("!BBHII",128,101|(128 if step==0 else 0),seq,stamp,0x123456)
   payload=struct.pack("!BBH",digit,8|(128 if step>=5 else 0),min(step+1,6)*160)
   ua.rtp.sendto(header+payload,remote)
   time.sleep(.020)
  time.sleep(.09)

def incoming(a,b,c,d,trigger):
 pathlib.Path(trigger).touch()
 first=d.receive_invite()
 d.respond(first,180,"Ringing",to_tag=d.tag)
 calls=[(a,a.receive_invite(),1200)]
 group_invite=c.receive_invite()
 c.respond(group_invite,180,"Ringing",to_tag=c.tag)
 cancelled=d.receive_method("CANCEL")
 d.respond(cancelled,200,"OK")
 d.respond(first,487,"Request Terminated",to_tag=d.tag)
 d.receive_method("ACK")
 calls.append((b,b.receive_invite(),2500))
 print("Unanswered SIM B primary group cancelled before fallback",flush=True)
 for ua,msg,expected in calls:
  expected_caller="100861" if ua==a else "100102"
  assert expected_caller in msg[1]["from"],msg[1]["from"]
  ua.respond(msg,180,"Ringing",to_tag=ua.tag)
  ua.respond(msg,200,"OK",body=ua.sdp(),to_tag=ua.tag)
 for ua,msg,expected in calls:ua.receive_method("ACK")
 cancellation=c.receive_method("CANCEL")
 c.respond(cancellation,200,"OK")
 c.respond(group_invite,487,"Request Terminated",to_tag=c.tag)
 c.receive_method("ACK")
 print("Unanswered member of ring group cancelled",flush=True)
 exchange([(ua,ua.rtp_target(msg),expected) for ua,msg,expected in calls])
 # Consult 203, cancel without hanging up SIM A, then commit a new consultation.
 # Both phones must hear the other phone's pattern, not the SIM downlink.
 for decision in ["*","#"]:
  remote=a.rtp_target(calls[0][1])
  transfer(a,remote,"*203")
  other=c.receive_invite()
  c.respond(other,180,"Ringing",to_tag=c.tag)
  c.respond(other,200,"OK",body=c.sdp(),to_tag=c.tag)
  c.receive_method("ACK")
  time.sleep(.35)
  exchange([(a,remote,decode(0x90)),(c,c.rtp_target(other),decode(0x90)),(b,b.rtp_target(calls[1][1]),2500)])
  transfer(a,remote,decision)
  retired=c if decision=="*" else a
  bye=retired.receive_method("BYE")
  retired.respond(bye,200,"OK")
  if decision=="#":calls[0]=(c,other,1200)
  exchange([(ua,ua.rtp_target(msg),expected) for ua,msg,expected in calls])
  print("Private consultation returned to 201" if decision=="*" else "Consultation committed to 203",flush=True)
 # Blind transfer back to 201.
 transfer(c,c.rtp_target(calls[0][1]),"201")
 a,c=c,a
 handoff=c.receive_invite()
 c.respond(handoff,180,"Ringing",to_tag=c.tag)
 c.respond(handoff,200,"OK",body=c.sdp(),to_tag=c.tag)
 c.receive_method("ACK")
 bye=a.receive_method("BYE")
 a.respond(bye,200,"OK")
 calls[0]=(c,handoff,1200)
 exchange([(ua,ua.rtp_target(msg),expected) for ua,msg,expected in calls])
 print("SIM A transferred back to 201 with SIM B audio isolated",flush=True)
 transfer(c,c.rtp_target(handoff),"042619")
 exchange([(ua,ua.rtp_target(msg),expected) for ua,msg,expected in calls])
 pathlib.Path(trigger+".accept").touch()
 bye=c.receive_method("BYE")
 c.respond(bye,200,"OK")
 calls=calls[1:]
 exchange([(ua,ua.rtp_target(msg),expected) for ua,msg,expected in calls])
 print("SIM A phone retained audio until client commit, then SIM B continued",flush=True)
 # The cellular call vanishes without a SIP hangup from this phone.
 pathlib.Path(trigger+".drop-b").touch()
 bye=b.receive_method("BYE")
 assert bye[1]["call-id"]==calls[0][1][1]["call-id"]
 b.respond(bye,200,"OK")
 time.sleep(.6)
 outbound([(b,"910012",2500)])
 print("Abrupt SIM B loss released its exact phone dialog and allowed redial",flush=True)

a=UA("201","FixtureSip201Only2026")
b=UA("202","FixtureSip202Only2026")
c=UA("203",os.environ["SIP_FIXTURE_GUEST_PASSWORD"])
d=UA("204",os.environ["SIP_FIXTURE_FOURTH_PASSWORD"])
try:
 a.register();b.register()
 outbound([(a,"910086",1200),(b,"910010",2500)])
 print("Concurrent calls used independent default SIM routes",flush=True)
 outbound([(b,"*1*10010",1200)])
 print("Explicit alternate SIM selector used",flush=True)
 c.register();d.register()
 incoming(a,b,c,d,sys.argv[1])
 print("Two inbound SIMs rang the intended extensions",flush=True)
 pathlib.Path(sys.argv[1]+".return").touch()
 refused=c.receive_invite()
 c.respond(refused,486,"Busy Here",to_tag=c.tag)
 c.receive_method("ACK")
 accepted=a.receive_invite()
 a.respond(accepted,200,"OK",body=a.sdp(),to_tag=a.tag)
 a.receive_method("ACK")
 exchange([(a,a.rtp_target(accepted),1200)])
 pathlib.Path(sys.argv[1]+".end-return").touch()
 returned_bye=a.receive_method("BYE")
 a.respond(returned_bye,200,"OK")
 print("Rejected transfer kept source; accepted reverse transfer delivered audio",flush=True)
finally:a.close();b.close();c.close();d.close()
