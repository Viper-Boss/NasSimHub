#!/usr/bin/env python3
import base64
import json
import os
import pathlib
import shutil
import socket
import subprocess
import time
import urllib.request
import uuid

ROOT=pathlib.Path(os.environ["SIP_TEST_ROOT"])
ROOT.mkdir(mode=0o700)
for name in ["etc","run","log","spool","var","db","keys","agi","state"]:
 (ROOT/name).mkdir(mode=0o700)
etc=ROOT/"etc"
module_dir=next(pathlib.Path("/usr/lib").glob("*/asterisk/modules"))
conf=f"""[directories]
astetcdir={etc}
astmoddir={module_dir}
astvarlibdir=/usr/share/asterisk
astdbdir={ROOT}/db
astkeydir={ROOT}/keys
astdatadir=/usr/share/asterisk
astagidir={ROOT}/agi
astspooldir={ROOT}/spool
astrundir={ROOT}/run
astlogdir={ROOT}/log
[options]
verbose=3
[files]
astctl=asterisk.ctl
"""
(etc/"asterisk.conf").write_text(conf)
(etc/"modules.conf").write_text("[modules]\nautoload=yes\nnoload=chan_dahdi.so\nnoload=chan_sip.so\n")
(etc/"http.conf").write_text("[general]\nenabled=yes\nbindaddr=127.0.0.1\nbindport=18088\n")
(etc/"ari.conf").write_text("[general]\nenabled=yes\npretty=no\n[test]\ntype=user\nread_only=no\npassword=TestFixtureARIOnly2026\n")
(etc/"rtp.conf").write_text("[general]\nrtpstart=19000\nrtpend=19100\n")
(etc/"logger.conf").write_text("[logfiles]\nconsole => notice,warning,error\n")
(etc/"pjsip.conf").write_text('#include "'+str(ROOT/'state/current/pjsip_nassimhub.conf')+'"\n')
(etc/"extensions.conf").write_text('[general]\nstatic=yes\nwriteprotect=yes\n#include "'+str(ROOT/'state/current/extensions_nassimhub.conf')+'"\n')
generation=ROOT/"state"/("generation-"+str(uuid.uuid4()))
config={"enabled":True,"administrator_id":"test-owner","listen_ip":"127.0.0.1","port":15060,"phone_network":"127.0.0.0/8","extensions":[{"number":"201","name":"test room","password":"FixtureSip201Only2026","allowed_lines":["sim-a"],"default_line":"sim-a"},{"number":"202","name":"test study","password":"FixtureSip202Only2026","allowed_lines":["sim-a","sim-b"],"default_line":"sim-b"}],"lines":[{"line_id":"sim-a","selector":1,"ring":["201"]},{"line_id":"sim-b","selector":2,"ring":["202"]}]}
owner=ROOT/"config.json"
owner.write_text(json.dumps(config))
owner.chmod(0o600)
subprocess.run([os.environ["SIP_CONFIG_TOOL"],"-config",str(owner),"-out",str(generation)],check=True)
shutil.copyfile(owner,generation/"config.json")
(generation/"config.json").chmod(0o600)
(ROOT/"state"/"current").symlink_to(generation.name)
print("TEST_ROOT",ROOT,flush=True)
with (ROOT/"asterisk.log").open("w") as logfile:
 process=subprocess.Popen(["asterisk","-C",str(etc/"asterisk.conf"),"-f","-g","-vvv"],stdout=logfile,stderr=subprocess.STDOUT,start_new_session=True)
 (ROOT/"pid").write_text(str(process.pid))
 try:
  for _ in range(60):
   if process.poll() is not None: raise RuntimeError("Asterisk stopped")
   try:
    req=urllib.request.Request("http://127.0.0.1:18088/ari/asterisk/info",headers={"Authorization":"Basic "+base64.b64encode(b"test:TestFixtureARIOnly2026").decode()})
    with urllib.request.urlopen(req,timeout=1) as response:
     assert response.status==200
    print("ARI READY",flush=True)
    break
   except OSError:time.sleep(.25)
  else:raise RuntimeError("ARI startup timed out")
  while process.poll() is None:
   if (ROOT/"stop").exists():break
   time.sleep(.25)
 finally:
  process.terminate()
  try:process.wait(timeout=5)
  except subprocess.TimeoutExpired:process.kill();process.wait()
