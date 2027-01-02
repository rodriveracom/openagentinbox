"""Runs only against disposable databases and loopback listeners."""
import os,subprocess as sp,sqlite3,tempfile,time,json,socket,threading,sys,base64
from pathlib import Path
from urllib.request import Request,urlopen
from urllib.error import HTTPError
from concurrent.futures import ThreadPoolExecutor
root=Path(__file__).resolve().parents[1]
profile=os.environ.get('TEST_PROFILE','debug')
binary=Path(os.environ['CARGO_TARGET_DIR'])/profile/'openagentinbox'
client=Path(os.environ['CARGO_TARGET_DIR'])/profile/'openagentinbox'
tmp=tempfile.TemporaryDirectory()
home=Path(tmp.name)
with socket.socket() as s:
 s.bind(('127.0.0.1',0));port=s.getsockname()[1]
origin=f'http://127.0.0.1:{port}'
env=dict(os.environ,HOME=str(home),INBOX_DATA=str(home/'db'),INBOX_PORT=str(port))
def cmd(*args,**kwargs):
 return sp.check_output([binary,*args],env={**env,**kwargs},text=True).strip()
op=cmd('init')
def start():
 global proc
 from fixture_server import launch
 proc=launch(binary,env,origin)
def stop():proc.terminate();proc.wait()
def api(token,path,data=None,status=200):
 req=Request(origin+'/api/'+path,data=json.dumps(data).encode() if data!=None else None,headers={'Authorization':'Bearer '+token,'Content-Type':'application/json'})
 try:r=urlopen(req)
 except HTTPError as e:r=e
 raw=r.read()
 assert r.status==status,(path,r.status,status,raw)
 return json.loads(raw)
def admin(p,**v):return api(op,'admin/'+p,v)
def seat(name):return admin('create',name=name)['token']
def bind(kind,address):return admin('bind',kind=kind,seat='alpha',address=address)
import hashlib,shutil
db=home/'db/console.sqlite'
def fetch(sql,args=()):
 with sqlite3.connect(db) as conn:return conn.execute(sql,args).fetchall()
def until(fn):
 for _ in range(120):
  if fn():return
  time.sleep(.025)
 raise AssertionError('projector stalled')
start()
try:
 a,b,g=map(seat,['alpha','beta','gamma'])
 managed=admin("create",name="managed",authMode="lease_only")
 assert managed["authMode"]=="lease_only" and "token" not in managed
 marker=fetch("SELECT key FROM agents WHERE name='managed'")[0][0]
 assert marker.startswith('managed:')
 first=admin("lease",seat="managed",runtime="one",scopes=1)
 assert first["epoch"]==1
 api(first["token"],"agent/inbox")
 assert "token" not in admin("rotate",name="managed")
 api(first["token"],"agent/inbox",status=401)
 print("PASS lease-only enrollment returns no durable bearer and rotation fences lease")
 rotated=fetch("SELECT key FROM agents WHERE name='managed'")[0][0]
 assert rotated.startswith('managed:') and rotated!=marker
 # Simulate a pre-marker managed seat during a clean shutdown.
 stop()
 with sqlite3.connect(db) as old:
  old.execute("UPDATE agents SET key=? WHERE name='managed'",(hashlib.sha256(b'old').hexdigest(),))
 start()
 legacy=admin("lease",seat="managed",runtime="upgraded",scopes=1)
 api(legacy["token"],"agent/inbox")
 assert fetch("SELECT key FROM agents WHERE name='managed'")[0][0].startswith("managed:")
 durable=g
 admin('mail-counts-access',name='gamma',allow=True)
 api(op,'admin/lease',dict(seat='gamma',runtime='forgot',scopes=1),409)
 api(durable,'agent/inbox')
 assert fetch("SELECT 1 FROM count_readers WHERE box='gamma'")
 expired=admin('lease',seat='gamma',authMode='lease_only',runtime='short',scopes=1,ttl=1)['token']
 converted=fetch("SELECT key FROM agents WHERE name='gamma'")[0][0]
 assert converted.startswith('managed:')
 assert not fetch("SELECT 1 FROM count_readers WHERE box='gamma'")
 admin('mail-counts-access',name='gamma',allow=True)
 time.sleep(1.1)
 api(expired,'agent/inbox',status=401)
 api(durable,'agent/inbox',status=401)
 api(durable,'agent/send',dict(to='beta',body='blocked',key='expired'),401)
 g=admin('lease',seat='gamma',authMode='lease_only',runtime='next',scopes=15)['token']
 assert fetch("SELECT key FROM agents WHERE name='gamma'")[0][0]==converted
 assert fetch("SELECT 1 FROM count_readers WHERE box='gamma'")
 admin('mail-counts-access',name='gamma',allow=False)
 print('PASS legacy marker upgrade, grant invalidation at conversion and retention at renewal')
 print('PASS expired lease cannot reactivate a durable seat key')
 def send(body,k,to='beta'):
  return api(a,'agent/send',dict(to=to,body=body,key=k,subject='payload'))['id']
 inline='é'*32768
 big=inline+'x'
 m=send(inline,'equal')
 n=send(big,'above')
 assert fetch('select length(body) from messages order by seq')==[(65536,),(0,)]
 assert api(b,'agent/peek/'+n)['body']==big
 api(g,'agent/peek/'+n,status=404)
 assert send(big,'above')==n
 text='🔥'*18000+' overflowneedle'
 third=send(text,'search')
 assert api(b,'agent/threads?q=overflowneedle')['rows'][0]['id']==third
 assert api(b,'agent/inbox?q=overflowneedle')['rows'][0]['id']==third
 print('PASS 65536 inclusive boundary, 65537 overflow, replay, visibility and overflow FTS')
 ep=bind('email','alpha@example.org')
 admin('enable',id=ep['id'])
 raw=b'r'*80000
 encoded=base64.b64encode(raw).decode()
 api(a,'agent/send',dict(to='peer@example.org',key='file',subject='large',body=big,fileName='report.txt',fileData=encoded))
 t=ep['token']
 claim=api(t,'channel/claim',{})
 assert claim['fileData']==encoded and claim['body']==big
 wire=api(t,'channel/receive',dict(event='wire',subject='large',body='wire',raw=encoded,to='alpha@example.org',**{'from':'peer@example.org'}))['id']
 assert api(a,'agent/email-original/'+wire)['base64']==encoded
 assert fetch('select length(data) from email_files')==[(0,)]
 assert fetch('select length(raw) from email_original')==[(0,)]
 assert fetch('select count(distinct digest) from payload_refs')==[(3,)]
 print('PASS large mail body, attachment and raw wire deduplicated across authorized reads')
 until(lambda:len(api(b,'agent/events')['events'])>=3)
 stop()
 with sqlite3.connect(db) as conn:
  # A historical system classification is metadata, never a subject heuristic.
  conn.execute("INSERT INTO system_notices VALUES(?)",(n,))
  seq=conn.execute("select min(seq) from projection where seat='beta'").fetchone()[0]
  conn.execute("update projection set offset=null where seat='beta'")
  conn.execute("update projection set kind='injected-conflict' where seq=?",(seq,))
 start()
 assert [r["id"] for r in api(b,"agent/threads?view=system")["rows"]]==[n]
 assert not api(g,"agent/threads?view=system")["rows"]
 assert not api(g,"agent/threads?q="+n)["rows"]
 assert [r["id"] for r in api(a,"agent/threads?view=external&q=wire")["rows"]]==[wire]
 api(a,"agent/threads?view=unknown",status=400)
 print("PASS historical notice, external text filter, UUID visibility and invalid filter rejection")
 until(lambda:api(b,'agent/events').get('fence'))
 send('later','later')
 beta_mark=fetch("select seq from desk_versions where seat='beta'")
 send('healthy','healthy','gamma')
 assert beta_mark and beta_mark==fetch("select seq from desk_versions where seat='beta'")
 assert fetch("select seq from desk_versions where seat='gamma'")>beta_mark
 until(lambda:api(g,'agent/events')['events'])
 assert not api(b,'agent/events')['events']
 assert api(op,'admin/overview')['projectionFences'][0]['seat']=='beta'
 assert fetch("select count(*) from projection where seat='beta' and offset is not null")==[(0,)]
 print('PASS conflict fences only beta, gamma advances, beta successors stay unacknowledged')
 stop()
 fetch("update projection set kind='delivered' where seq=?",(seq,))
 cmd('reindex-events')
 start()
 until(lambda:len(api(b,'agent/events')['events'])>=4)
 pending="select count(*) from projection where offset is null"
 acked="select seq,offset from projection where seat='beta' order by seq"
 until(lambda:fetch(pending)==[(0,)])
 before=fetch(acked)
 stop()
 # Lose the acknowledgements but keep the log: replay must find each record, not append it again.
 fetch("update projection set offset=null where seat='beta'")
 start()
 until(lambda:fetch(pending)==[(0,)])
 assert fetch(acked)==before,(before,fetch(acked))
 print('PASS lost acknowledgements reuse the published records')
 stop()
 # The fence keeps the projector away so that one event stays pending mid-stream.
 held=before[2][0]
 fetch("insert into projection_fences values('beta',?,'test hold',0)",(held,))
 fetch("update projection set offset=null where seq=?",(held,))
 start()
 page=api(b,'agent/events')
 assert [e['seq'] for e in page['events']]==[x[0] for x in before[:2]] and page['cursor']==before[1][0],page
 page=api(b,'agent/events?after='+str(page['cursor']))
 assert not page['events'] and page['cursor']==before[1][0],page
 stop()
 fetch("delete from projection_fences where seat='beta'")
 start()
 until(lambda:fetch(pending)==[(0,)])
 assert fetch(acked)==before
 print('PASS reads stop at a pending offset without advancing the cursor')
 cmd('snapshot',home/'snapshot')
 stop()
 root=home/'db/blobs'
 obj=hashlib.sha256(big.encode()).hexdigest()
 blob=root/obj[:2]/obj
 old=time.time()-90000
 orphan=blob.parent/(obj[:2]+'0'*62)
 orphan.write_bytes(b'orphan')
 os.utime(orphan,(old,old));os.utime(blob,(old,old))
 assert json.loads(cmd('prune-blobs'))['removed']==1 and blob.exists() and not orphan.exists()
 blob.write_bytes(b'?'*len(big.encode()))
 start()
 api(b,'agent/peek/'+n,status=503)
 stop()
 restored=home/'restored';restored.mkdir(mode=0o700)
 shutil.copy(home/'snapshot',restored/'console.sqlite')
 env['INBOX_DATA']=str(restored)
 start()
 assert api(b,'agent/peek/'+n)['body']==big
 assert api(a,'agent/email-original/'+wire)['base64']==encoded
 print('PASS explicit repair, safe offline sweep, corrupt object refusal and standalone snapshot restore')
finally:
 if proc.poll() is None:stop()
