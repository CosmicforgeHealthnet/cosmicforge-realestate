"""Business event schema catalogue and producer drift gate."""
import json,re,sys
from pathlib import Path
ROOT=Path(__file__).resolve().parents[2]
SERVICE=ROOT/'archive/business-operations-service'
uuid={'type':'string','format':'uuid','pattern':'^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$'}
string={'type':'string'}
events=set()
for p in (SERVICE/'internal').rglob('*.go'):
 if not p.name.endswith('_test.go'):events.update(re.findall(r'"((?:business|property|inventory|rate_plan|listing|channel|reservation|revenue|pricing|guest|corporate|hospitality|night_audit|room|group|loyalty|service_recovery|review|communication|inbox|ai|automation|messaging|support|quality|reputation|finance|housekeeping|development|professional|data_room|risk|dispute|analytics|lead|campaign|storefront|manager|maintenance|access|tenancy|rental|leasing|commercial|land|sale|project|insurance|financing|integration|brand|upsell|funnel|agreement|fiscal|shortlet|hotel|reconciliation|content|migration)\.[a-z_.]+\.v[1-9][0-9]*)"',p.read_text(encoding='utf-8')))
# Offers were added after the retained source was archived.
events.update(re.findall(r'"(market\.[a-z_.]+\.v[1-9][0-9]*)"',(ROOT/'services/property-operations-service/origins/business/internal/http/market_offers.go').read_text(encoding='utf-8')))
events.update(re.findall(r'"(stay\.[a-z_.]+\.v[1-9][0-9]*)"',(ROOT/'services/property-operations-service/origins/business/internal/http/stay_desk.go').read_text(encoding='utf-8')))
OPS=set('market|stay|review|communication|inbox|ai|automation|messaging|support|quality|reputation|finance|housekeeping|development|professional|data_room|risk|dispute|analytics|lead|campaign|storefront|manager|maintenance|access|tenancy|rental|leasing|commercial|land|sale|project|insurance|financing|integration|brand|upsell|funnel|agreement|fiscal|shortlet|hotel|reconciliation|content'.split('|'))
changed=[]
for name in sorted(events):
 props={'organisation_id':uuid,'target_id':uuid,'action':string,'reason':string,'expired_at':{'type':'string','format':'date-time'}};required=['organisation_id']
 if name=='business.notification.requested.v1':props={'job_id':uuid,'key_id':string,'ciphertext':{'type':'string','contentEncoding':'base64','minLength':32}};required=list(props)
 elif name=='business.account.registered.v1':props.update(account_id=uuid,organisation_state={'const':'DRAFT'});required+=['account_id','organisation_state']
 elif name=='business.staff.updated.v1':props.update(staff_id=uuid,account_id=uuid,status=string,version={'type':'integer','minimum':1});required+=['staff_id','account_id','status','version']
 elif name=='business.capacity.changed.v1':props.update(capacity_id=uuid,code=string,status={'enum':['DECLARED','PENDING','ACTIVE','RESTRICTED','SUSPENDED','EXPIRED']},expires_at={'type':['string','null'],'format':'date-time'});required+=['capacity_id','code','status']
 elif name in ('business.verified.v1','business.restricted.v1','business.organisation.verification_pending.v1'):props.update(verification_id=uuid,state={'enum':['ACTIVE','RESTRICTED','KYB_PENDING']},expires_at={'type':['string','null'],'format':'date-time'});required+=['state'];
 elif name.startswith(('inventory.','rate_plan.','listing.','channel.','reservation.','revenue.','pricing.','guest.','corporate.','hospitality.','night_audit.','room.','group.','loyalty.','service_recovery.','migration.')):
  props.update(property_id=uuid,operation=string,version={'type':'integer','minimum':1},snapshot={'type':'object'});required+=['property_id','target_id','operation','version','snapshot']
  if name=='listing.viewing.updated.v1':required.remove('property_id') # a parcel of land has no property yet
 elif name.split('.')[0] in OPS:
  props.update(property_id=uuid,operation=string,state=string,version={'type':'integer','minimum':1},snapshot={'type':'object'});required+=['target_id','operation','state','version','snapshot']
 elif name.startswith('business.approval.'):
  props.update(approval_id=uuid,requester_id=uuid,state={'enum':['DRAFT','PENDING','APPROVED','REJECTED','EXPIRED','CANCELLED']},level={'type':'integer','minimum':0},policy_id=uuid,policy_version={'type':'integer','minimum':1});required+=['approval_id','state','policy_id','policy_version']
 else:required+=['target_id']
 schema={'$schema':'https://json-schema.org/draft/2020-12/schema','$id':'https://contracts.cosmicforge.realestate/events/business/'+name+'.schema.json','title':name,'description':'Producer business-operations-service. Canonical subject realestate.'+('' if name.startswith('business.') else 'business.')+name+'. State and outbox commit atomically; at-least-once consumers deduplicate event_id. Secret-bearing Notification requests are encrypted, not plaintext.','allOf':[{'$ref':'../../schemas/event-envelope.schema.json'}],'properties':{'event_type':{'const':name},'producer':{'const':'business-operations-service'},'payload':{'type':'object','properties':props,'required':required,'additionalProperties':True}}}
 path=ROOT/'contracts/events/business'/f'{name}.schema.json';text=json.dumps(schema,indent=2)+'\n'
 if not path.exists() or path.read_text(encoding='utf-8')!=text:
  changed.append(str(path.relative_to(ROOT)))
  if '--check'not in sys.argv:path.parent.mkdir(parents=True,exist_ok=True);path.write_text(text,encoding='utf-8',newline='\n')
existing={p.name.removesuffix('.schema.json') for p in (ROOT/'contracts/events/business').glob('*.schema.json')}
if existing-events:raise SystemExit('Unreferenced Business schemas: '+str(existing-events))
if '--check'in sys.argv and changed:raise SystemExit('Business event schema drift: '+','.join(changed))
print(f'{len(events)} Business event schemas '+('verified' if '--check'in sys.argv else 'generated'))
