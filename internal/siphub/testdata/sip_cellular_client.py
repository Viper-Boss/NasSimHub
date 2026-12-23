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

def exchange(legs):
 received=[0]*len(legs)
 for seq in range(50):
  for index,(ua,remote,expected) in enumerate(legs):
   ua.rtp.sendto(struct.pack("!BBHII",128,0,seq,seq*160,0x123456+index)+bytes([0x90])*160,remote)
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

def incoming(a,b,c,trigger):
 pathlib.Path(trigger).touch()
 calls=[(a,a.receive_invite(),1200),(b,b.receive_invite(),2500)]
 group_invite=c.receive_invite()
 c.respond(group_invite,180,"Ringing",to_tag=c.tag)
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
 # Hang up from the phones using the incoming dialog's reversed parties.
 for ua,msg,expected in calls:
  fields=msg[1]
  uri=fields["contact"].strip("<>").split(";")[0]
  ua.request("BYE",uri,fields["call-id"],1,fields["to"]+";tag="+ua.tag,fields["from"])
 for ua,_,_ in calls:ua.response(200)
 time.sleep(.4)

a=UA("201","FixtureSip201Only2026")
b=UA("202","FixtureSip202Only2026")
c=UA("203",os.environ["SIP_FIXTURE_GUEST_PASSWORD"])
try:
 a.register();b.register()
 outbound([(a,"910086",1200),(b,"910010",2500)])
 print("Concurrent calls used independent default SIM routes",flush=True)
 outbound([(b,"*1*10010",1200)])
 print("Explicit alternate SIM selector used",flush=True)
 c.register()
 incoming(a,b,c,sys.argv[1])
 print("Two inbound SIMs rang the intended extensions",flush=True)
finally:a.close();b.close();c.close()
