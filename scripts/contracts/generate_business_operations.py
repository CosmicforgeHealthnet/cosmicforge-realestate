"""Generate Sections 3â€“7 OpenAPI/Postman together. No runtime secrets or network IO.
Run from repository root: python scripts/contracts/generate_business_operations.py
--check compares generated artifacts without changing them.
"""
import json,re,sys,copy,os,tempfile
from pathlib import Path
ROOT=Path(__file__).resolve().parents[2]
SERVICE=ROOT/'services/business-operations-service'
USED_OPERATION_IDS=set()

def write_contract(path,text):
 path.parent.mkdir(parents=True,exist_ok=True)
 if not path.resolve().is_relative_to(ROOT.resolve()):raise RuntimeError('Contract output outside repository')
 temporary=None
 try:
  with tempfile.NamedTemporaryFile(mode='w',encoding='utf-8',newline='\n',dir=path.parent,prefix='.business-contract-',suffix='.tmp',delete=False) as output:
   temporary=Path(output.name);output.write(text)
  os.replace(temporary,path)
 finally:
  if temporary is not None:temporary.unlink(missing_ok=True)

UID='019a5fb0-0000-7000-8000-000000000001'
DATE='2026-10-30T12:00:00Z'
def ref(n):return {'$ref':'#/components/schemas/'+n}
def obj(props,required=(),closed=False):
 d={'type':'object','properties':props,'additionalProperties':not closed}
 if required:d['required']=list(required)
 return d
def arr(s):return {'type':'array','items':s}
def fields(**kw):return obj({k:typ(v) for k,v in kw.items()})
TYPE_NAMES={
 'smartaccess':{'Device':'AccessAdapterDevice','DeviceProof':'AccessAdapterDeviceProof','Request':'AccessAdapterRequest','Observation':'AccessAdapterObservation'},
 'hospitality':{'FolioCloseReview':'PMSFolioCloseReview','Group':'PMSGroup','RoomStatus':'PMSRoomStatus','Assignment':'PMSAssignment','Stay':'PMSStay','Folio':'PMSFolio','Item':'PMSItem'},
 'crm':{'StayHistory':'CRMStayHistory','StayFact':'CRMStayFact','Profile':'CRMProfile','PrivateProfile':'CRMPrivateProfile','Guest':'CRMGuest','GuestView':'CRMGuestView','Corporate':'CRMCorporateCustomer','CorporateTerms':'CRMCorporateTerms','CorporateContact':'CRMCorporateContact','CorporateContract':'CRMCorporateContract'},
 'reservations':{'Policy':'ReservationPolicy','Reservation':'Reservation','Room':'ReservationRoom','RoomCommand':'ReservationRoomCommand','GuestCommand':'ReservationGuestCommand','Create':'ReservationCreate','Detail':'ReservationDetail','Command':'ReservationMutation','SourceCommand':'ReservationSourceCommand','Acceptance':'ReservationAcceptance','FinancialGroupView':'ReservationFinancialGroupView'},
 'payment':{'Policy':'PaymentPolicy','Component':'PaymentComponent','Quote':'PaymentLockedQuote','IntentInput':'PaymentIntentInput','Intent':'PaymentIntent','Receipt':'PaymentReceipt'},
}
def typ(t,package=None):
 t=t.strip()
 if t.startswith('*'):return typ(t[1:],package)
 if t.startswith('[]'):return arr(typ(t[2:],package))
 if t in ('ids.ID',):return {'type':'string','format':'uuid','pattern':'^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$','example':UID}
 if t=='time.Time':return {'type':'string','format':'date-time','example':DATE}
 if t=='bool':return {'type':'boolean'}
 if t=='float64':return {'type':'number'}
 if t in ('int','int32','int64','uint64'):return {'type':'integer','format':'int64'}
 if t in ('string','permissions.Permission','State','organisation.State','Protocol','Kind','portfolio.Kind'):return {'type':'string'}
 if t in ('json.RawMessage','any') or t.startswith('map['):return {'type':'object','additionalProperties':True}
 if '.' in t:
  namespace,name=t.split('.',1)
  return ref(TYPE_NAMES.get(namespace,{}).get(name,name))
 if package in TYPE_NAMES:return ref(TYPE_NAMES[package].get(t,t))
 return ref(t.split('.')[-1])
S={}
for p in (SERVICE/'internal').rglob('*.go'):
 if '_test.go' in p.name or 'repositories' in p.parts:continue
 text=p.read_text(encoding='utf-8')
 package=re.search(r'^package (\w+)',text,re.M)[1]
 for m in re.finditer(r'type (\w+) struct \{([^}]+)\}',text,re.S):
  props={};required=[]
  for fm in re.finditer(r'\w+\s+([^\n`]+)\s+`json:"([^",]+)([^"`]*)"`',m[2]):
   t,name,opt=fm.groups()
   if name=='-':continue
   props[name]=typ(t,package)
   if 'omitempty' not in opt:required.append(name)
  if props:S[TYPE_NAMES.get(package,{}).get(m[1],m[1])]=obj(props,required,True)
# Explicit inline command schemas, optional defaults are documented below.
def command(name,required=(),**kw):S[name]=obj({k:typ(v) for k,v in kw.items()},required,True)
command('DeviceLabel',('label','version'),label='string',version='int64')
command('RenewKYB',('previous_verification_id',),previous_verification_id='ids.ID')
command('Password',('password',),password='string')
command('PasswordChange',('current_password','new_password'),current_password='string',new_password='string')
command('Refresh',('refresh_token',),refresh_token='string')
command('Code',('code',),code='string')
command('MFAVerify',('code',),code='string',mfa_token='string',recovery='bool')
command('SelectOrganisation',('organisation_id',),organisation_id='ids.ID')
command('AcceptInvitation',('invitation_token',),invitation_token='string',password='string',display_name='string')
command('Evidence',('media_id','evidence_type'),media_id='ids.ID',evidence_type='string')
command('HandoverFinish',('version','reason'),version='int64',reason='string')
command('Activation',('active','version'),active='bool',version='int64',approval_id='ids.ID')
command('Reason',('reason',),reason='string')
command('ApprovalCancel',('reason','version'),reason='string',version='int64')
command('Version',('version',),version='int64')
command('CapacityDeclare',('code',),code='string')
command('CapacityRestrict',('version','status','reason'),version='int64',status='string',reason='string')
command('CapacityRefresh',('verification_id','version'),verification_id='ids.ID',version='int64')
command('CapacityCase',('media_id','evidence_type'),media_id='ids.ID',evidence_type='string')
command('Pack',('code','required_capacities','enabled'),code='string',required_capacities='[]string',enabled='bool',version='int64')
command('Lifecycle',('state','version','reason'),state='string',version='int64',reason='string',approval_id='ids.ID')
command('Representative',('account_id','verification_id','version','reason','approval_id'),account_id='ids.ID',verification_id='ids.ID',version='int64',reason='string',approval_id='ids.ID')
# Typed response projections, matching handlers (no credentials in list data).
S['Scope']=fields(organisation_id='ids.ID',kind='string',id='ids.ID')
S['Account']=fields(account_id='ids.ID',email='string',display_name='string',status='string',version='int64',created_at='time.Time')
S['Organisation']=fields(organisation_id='ids.ID',name='string',registered_name='string',registration_number='string',category='string',jurisdiction='string',currency='string',timezone='string',state='string',version='int64',representative_account_id='ids.ID',created_at='time.Time',updated_at='time.Time')
S['Hierarchy']=fields(id='ids.ID',organisation_id='ids.ID',name='string',status='string',version='int64',created_at='time.Time',updated_at='time.Time',region_id='ids.ID',branch_id='ids.ID',department_id='ids.ID',timezone='string',currency='string')
S['Session']=fields(session_id='ids.ID',device_id='ids.ID',organisation_id='ids.ID',created_at='time.Time',expires_at='time.Time',last_refreshed_at='time.Time',revoked_at='time.Time',mfa_at='time.Time')
S['Device']=fields(device_id='ids.ID',label='string',platform='string',risk_flags='[]string',created_at='time.Time',last_seen_at='time.Time',version='int64',retired_at='time.Time')
S['MFAMethod']=fields(method_id='ids.ID',kind='string',status='string',created_at='time.Time',confirmed_at='time.Time')
S['Membership']=fields(membership_id='ids.ID',organisation_id='ids.ID',name='string',status='string',role_id='ids.ID',effective_at='time.Time',expires_at='time.Time')
S['Role']=fields(role_id='ids.ID',role_key='ids.ID',name='string',version='int64',active='bool',senior_emergency_eligible='bool',created_at='time.Time',capabilities='[]string')
S['Permission']=fields(code='string',description='string')
S['Staff']=fields(staff_id='ids.ID',account_id='ids.ID',display_name='string',email='string',role_id='ids.ID',role_name='string',role_version='int64',department_id='ids.ID',team_id='ids.ID',kind='string',status='string',scope_kind='string',scope_id='ids.ID',effective_at='time.Time',expires_at='time.Time',version='int64',grants='[]scopeGrantCommand')
S['Invitation']=fields(invitation_id='ids.ID',staff_id='ids.ID',account_id='ids.ID',email='string',role_id='ids.ID',status='string',expires_at='time.Time',accepted_at='time.Time',created_at='time.Time')
S['Capacity']=fields(capacity_id='ids.ID',code='string',status='string',verification_link_id='ids.ID',effective_at='time.Time',expires_at='time.Time',restricted_at='time.Time',version='int64',authorizes='bool')
S['CapabilityPack']=fields(capability_pack_id='ids.ID',code='string',required_capacities='[]string',enabled='bool',version='int64')
S['VerificationLink']=fields(verification_link_id='ids.ID',case_id='ids.ID',provider_status='string',expires_at='time.Time',provider_updated_at='time.Time',updated_at='time.Time')
S['PolicyResult']=obj({'policy':ref('Policy'),'policy_key':typ('ids.ID')})
S['ApprovalResult']=obj({'approval':ref('View'),'version':typ('int64'),'operation_digest':{'type':'string'},'context':obj({'operation':{'type':'object'},'reason':{'type':'string'},'amount_minor':{'type':['integer','null']},'currency':{'type':['string','null']}})})
S['Evaluation']=obj({'required':{'type':'boolean'},'policy':ref('Policy'),'operation_digest':{'type':'string'},'scope':ref('Scope')})
S['Delegation']=fields(delegation_id='ids.ID',delegator_membership_id='ids.ID',delegate_membership_id='ids.ID',capability='string',scope_kind='string',scope_id='ids.ID',inherit='bool',effective_at='time.Time',expires_at='time.Time',revoked_at='time.Time',require_mfa='bool',amount_limit_minor='int64',currency='string',reason='string')
S['Emergency']=fields(break_glass_id='ids.ID',membership_id='ids.ID',scope_kind='string',scope_id='ids.ID',capabilities='[]string',reason='string',expires_at='time.Time',revoked_at='time.Time',reviewed_by='ids.ID',review_reason='string',reviewed_at='time.Time')
S['Audit']=fields(id='ids.ID',actor_id='ids.ID',action='string',target_type='string',target_id='ids.ID',correlation_id='string',change_context='json.RawMessage',occurred_at='time.Time')
S['BooleanResult']=fields(logged_out='bool',revoked='bool',removed='bool',verified='bool',changed='bool',sessions_revoked='bool',reviewed='bool')
S['Acceptance']=fields(account_id='ids.ID',organisation_id='ids.ID',staff_id='ids.ID',login_required='bool')
S['Recovery']=fields(recovery_codes='[]string')
S['TokenSelection']=fields(access_token='string',expires_at='time.Time')
S['Handover']=fields(handover_id='ids.ID',staff_id='ids.ID',successor_membership_id='ids.ID',status='string',reason='string',evidence_ids='[]ids.ID',version='int64',staff_version='int64',initiated_by='ids.ID',acknowledged_by='ids.ID',acknowledged_at='time.Time',completed_by='ids.ID',completed_at='time.Time',completion_reason='string',created_at='time.Time')
S['EffectiveCapacity']=fields(code='string',status='string',supported='bool',authorizes='bool',expires_at='time.Time')
S['Closure']=fields(ready='bool',blockers='[]string')
S['LifecycleResult']=fields(state='string',version='int64')
S['PackEvaluation']=fields(capability_pack_id='ids.ID',authorizes='bool')
# Version/default policy differs from JSON omitempty in a few command types.
for n in ('ProfilePatch','staffPatch','decisionCommand'):
 S[n]['required']=['version']+(['reason'] if n!='ProfilePatch' else [])
S['decisionCommand']['required']=['version','level','outcome','reason']
S['hierarchyCommand']['required']=[]
S['roleCommand']['required']=['name','capabilities']
S['policyCommand']['required']=['action','risk','levels']
S['approvalCommand']['required']=['action','operation','reason']
S['scopeGrantCommand']['required']=['capability','scope_kind']
S['invitationCommand']['required']=['email','role_id','grants','reason']
S['delegationCommand']['required']=['delegate_membership_id','grant','reason']
S['emergencyCommand']['required']=['scope_kind','scope_id','capabilities','reason']
# Explicit nullable projection fields are emitted as JSON null by PostgreSQL.
for name in ('Session','Hierarchy','Device','Staff','Invitation','Capacity','VerificationLink','Delegation','Emergency'):
 for k,v in S[name]['properties'].items():
  if k in ('revoked_at','mfa_at','last_refreshed_at','expires_at','restricted_at','verification_link_id','provider_updated_at','region_id','branch_id','department_id','team_id','amount_limit_minor','currency','reviewed_by','review_reason','reviewed_at','accepted_at','organisation_id'):
   v['type']=[v.get('type','string'),'null']
R=[]
def route(method,path,cap='',req=None,res='BooleanResult',status=200,idem=False,mfa=False,public=False,notes=''):
 R.append(dict(method=method,path='/api/v1/business'+path,capability=cap,request=req,response=res,status=status,idempotent=idem,step_up=mfa,public=public,notes=notes))
route('POST','/auth/register',req='Registration',res='Registered',status=201,idem=True,public=True,notes='Registration creates a DRAFT organisation. Retry fingerprint is peppered; no token response is cached.')
route('POST','/auth/login',req='Login',res='LoginResult',public=True,notes='Returns tokens OR a short lived single use MFA challenge. Generic credential errors; account/client rate limits.')
route('POST','/auth/refresh',req='Refresh',res='Tokens',public=True,notes='Rotates once. Reuse invalidates the entire token family, including access tokens. A concurrent loser triggers family revocation.')
for path in ('logout','logout-all'):route('POST','/auth/'+path)
route('POST','/auth/password/change',req='PasswordChange',mfa=True,notes='Requires the current password; when MFA is configured, recent step-up is required. Revokes all sessions.')
route('GET','/account',res='Account')
route('POST','/auth/mfa/enrol',req='enrolMFABody',res='Enrolment',status=201,notes='kind defaults to TOTP; EMAIL uses the account email, SMS requires phone in E.164 form. TOTP returns its seed only during enrolment; EMAIL/SMS queue an encrypted Notification challenge and return no secret or code. Confirm possession before activation; only one method may be pending/active per account.')
route('POST','/auth/mfa/confirm',req='Code',res='Recovery',notes='Single confirmation returns eight one-time recovery codes; store securely. Other sessions are revoked.')
route('POST','/auth/mfa/verify',req='MFAVerify',res='Tokens',public=True,notes='With mfa_token completes login and returns Tokens; without it requires account authentication and returns {verified:true}. Recovery=true accepts one unused recovery code; TOTP replay is rejected.')
route('GET','/auth/mfa',res='List:MFAMethod')
route('POST','/auth/mfa/challenge',res='DeliveryChallenge',status=202,idem=True,notes='Authenticated EMAIL/SMS step-up challenge, bound to this live session; five-minute expiry and five attempts. TOTP uses its authenticator app. Idempotent retries replay the original queue acceptance, not delivery; expired challenges require a new key.')
route('DELETE','/auth/mfa',req='Password',mfa=True,notes='Recent MFA plus password; removes method and revokes all sessions.')
route('GET','/sessions',res='List:Session')
route('DELETE','/sessions/{session_id}')
route('GET','/devices',res='List:Device')
route('PATCH','/devices/{id}',req='DeviceLabel',res='Device')
route('DELETE','/devices/{id}',res='BooleanResult',notes='Revokes all sessions associated with this account-owned device; client labels never establish trust.')
route('GET','/memberships',res='List:Membership')
route('POST','/auth/organisation',req='SelectOrganisation',res='TokenSelection',notes='Validates a live membership and changes only this session. Use returned access token. The signed Gateway organisation must match the account token.')
route('POST','/staff/invitations/accept',req='AcceptInvitation',res='Acceptance',public=True,notes='Token from secure Notification delivery is single use and expires. Existing active accounts must authenticate as the invited account. New provisional accounts set a password; no credentials are reset for existing accounts.')
# Annex D.36 partner API: partner key (X-CF-Partner-Key, SHA-256 fingerprint of a secret held in the partner secret manager), integration-client scopes, per-credential one-minute rate windows shared by every replica, and SANDBOX credentials that only ever see synthetic fixtures.
route('GET','/partner/v1/me',res='PartnerIdentity',public=True,notes='Returns the authenticated integration client, environment, scopes and the remaining requests in the current one-minute window. 401 for unknown, expired, revoked or suspended-client keys; 429 with Retry-After once the client rate limit is reached.');R[-1]['transport']='partner'
route('GET','/partner/v1/reservations','reservations:read',res='PartnerReservationList',public=True,notes='Partner-safe reservation projection without guest identity, contact or payment data, keyset-paged by updated_at (next_updated_since). PRODUCTION credentials read the owning organisation only; SANDBOX credentials receive fixed synthetic fixtures flagged sandbox=true. Requires the reservations:read client scope.');R[-1]['transport']='partner'
route('GET','/organisation','organisation:read',res='Organisation')
route('GET','/profile','organisation:read',res='Organisation',notes='Explicit Annex D.1 compatibility alias of GET /organisation; identical handler and security.')
route('PATCH','/profile','organisation:write','ProfilePatch','Organisation',notes='Explicit Annex D.1 compatibility alias of PATCH /organisation; identical versioning, validation and security.')
route('GET','/verification','organisation:read',res='VerificationLink',notes='Explicit Annex D.2/Annex E projection alias of GET /organisation/verification. Section 4 authority workflows are not exposed.')
route('GET','/capabilities','organisation:read',res='List:EffectiveCapacity',notes='Annex D.1 effective operating-capacity projection. Unsupported, unverified, expired and restricted capacities cannot authorize.')
route('PATCH','/organisation','organisation:write','ProfilePatch','Organisation',notes='Current version required. Registered identity fields are editable only in DRAFT; later changes require an authoritative review.')
route('POST','/organisation/verification','organisation:verify',res='Case',status=202,mfa=True,notes='Uses stable organisation-scoped provider idempotency and authenticated current-status lookup; no automatic approval.')
route('GET','/organisation/verification','organisation:read',res='VerificationLink')
route('POST','/organisation/verification/renew','organisation:verify','RenewKYB','Case',202,mfa=True,notes='Existing authenticated reverify contract; stable key from previous case. Preserves immutable linkage history and restricts operations pending renewed authoritative approval.')
route('POST','/organisation/verification/refresh','organisation:verify',res='Case')
route('POST','/organisation/verification/submit','organisation:verify',res='Case',status=202,mfa=True)
route('POST','/organisation/verification/evidence','organisation:verify','Evidence','Evidence',201,True,True)
route('GET','/organisation/capacities','organisation:read',res='List:Capacity')
route('POST','/organisation/capacities','capacity:write','CapacityDeclare','Capacity',201,True,True)
route('PATCH','/organisation/capacities/{id}','capacity:write','CapacityRestrict','Capacity',200,True,True)
route('POST','/organisation/capacities/{id}/verification-case','capacity:write','CapacityCase','Case',202,mfa=True,notes='Opens the organisation\'s OPERATING_CAPACITY case in the Verification Service (caller_reference capacity:<CODE>), attaches the Media evidence, submits it and requests processing. The decision belongs to Verification; refresh reads it back.')
route('POST','/organisation/capacities/{id}/verification','capacity:write','CapacityRefresh','Capacity',mfa=True,notes='Reads the authoritative OPERATING_CAPACITY case back from the Verification Service and binds it only if it is this organisation\'s case for exactly this capacity code. Generic KYB does not establish capacity eligibility.')
route('GET','/organisation/capability-packs','organisation:read',res='List:CapabilityPack')
route('POST','/organisation/capability-packs','capacity:write','Pack','CapabilityPack',200,True,True)
route('POST','/organisation/capability-packs/{id}/evaluate','organisation:read',res='PackEvaluation')
route('POST','/organisation/lifecycle','organisation:read','Lifecycle','LifecycleResult',200,True,True,notes='Primary representative only. Resume requires current KYB and exact independent approval; closure of a previously active business requires downstream readiness contracts.')
route('GET','/organisation/closure-readiness','organisation:read',res='Closure')
route('POST','/organisation/representative','organisation:write','Representative','Organisation',200,True,True,notes='503 until the Verification provider supports legal representative assertions. Requires active successor and exact independent approval; does not grant successor permissions.')
for path in ('regions','branches','departments','teams'):
 route('GET','/'+path,'hierarchy:read',res='List:Hierarchy',notes='Results filtered by trusted scope after stable database pagination; next_offset advances over scanned candidates.')
 route('POST','/'+path,'hierarchy:write','hierarchyCommand','Hierarchy',201,True,notes='Name required. Departments require branch_id; teams require department_id. Currency/timezone inherit from organisation unless specified for a branch.')
 route('GET','/'+path+'/{id}','hierarchy:read',res='Hierarchy')
 route('PATCH','/'+path+'/{id}','hierarchy:write','hierarchyCommand','Hierarchy',200,True,notes='Current version required. Lifecycle and parent changes require recent MFA and scope authority at both old and new parent.')
route('GET','/staff','staff:read',res='List:Staff')
route('POST','/staff','staff:invite','invitationCommand','Invitation',201,True,True,notes='Notification Service delivers a protected token; raw token never returned. After first activation, exact independent STAFF_ROLE_CHANGE approval is required. During initial onboarding only the representative may configure privileges with MFA.')
route('GET','/staff/me',res='Staff')
route('GET','/staff/{staff_id}/handover','staff:read',res='Handover')
route('POST','/staff/{staff_id}/handover','staff:write','handoverCommand','Handover',201,True,True,notes='Evidence references only. Successor must already have scope authority; departing staff lose access immediately. No permission is transferred by handover.')
route('POST','/staff/{staff_id}/handover/{id}/acknowledge','staff:read','HandoverFinish','Handover',200,True,True,notes='Only the designated active successor can acknowledge.')
route('POST','/staff/{staff_id}/handover/{id}/complete','staff:write','HandoverFinish','Handover',200,True,True,notes='An administrator other than departing staff completes the acknowledged handover. Final termination uses PATCH staff; completed evidence is immutable.')
route('GET','/staff/{staff_id}','staff:read',res='Staff')
route('PATCH','/staff/{staff_id}','staff:write','staffPatch','Staff',200,True,True,notes='Normal termination requires completed acknowledged handover; immediate suspension remains available. Role/scope expansion needs exact independent approval after activation; self escalation forbidden. Suspension/termination immediately revoke sessions selected into this organisation.')
route('GET','/staff/invitations','staff:invite',res='List:Invitation')
route('POST','/staff/invitations/{id}/revoke','staff:invite','Reason','BooleanResult',200,True,True)
route('GET','/permissions','permissions:read',res='List:Permission')
route('GET','/roles','roles:read',res='List:Role')
route('POST','/roles','roles:write','roleCommand','Role',201,True,True,notes='Creates explicit versioned capability mapping. Exact independent STAFF_ROLE_CHANGE approval required after activation; role name never authorizes.')
route('GET','/roles/{id}','roles:read',res='Role')
route('PATCH','/roles/{id}','roles:write','roleCommand','Role',201,True,True,notes='Creates next immutable role version. Existing memberships retain their current version until an approved reassignment.')
route('POST','/roles/{id}/activation','roles:write','Activation','Role',200,True,True)
route('GET','/approval-policies','policies:read',res='List:PolicyResult')
route('POST','/approval-policies','policies:write','policyCommand','PolicyResult',201,True,True)
route('GET','/approval-policies/{id}','policies:read',res='PolicyResult')
route('PATCH','/approval-policies/{id}','policies:write','policyCommand','PolicyResult',201,True,True,notes='Creates immutable next policy version. Existing approval requests keep their original policy snapshot.')
route('POST','/approval-policies/{id}/activation','policies:write','Activation','PolicyResult',200,True,True)
route('POST','/approval-policies/evaluate','approvals:create','approvalCommand','Evaluation',mfa=True)
route('GET','/approvals','approvals:read',res='List:ApprovalResult')
route('POST','/approvals','approvals:create','approvalCommand','ApprovalResult',201,True,True,notes='Binds canonical operation digest and immutable policy version; amounts are integer minor units with currency. Drafts must be submitted before decisions.')
route('GET','/approvals/{id}','approvals:read',res='ApprovalResult')
route('POST','/approvals/{id}/decision','approvals:decide','decisionCommand','ApprovalResult',200,True,True,notes='Also requires current-level approver capability, scope and amount limit. Ordered independent approvers; no self approval or one actor across independent levels. Atomic row lock and version protect concurrency.')
route('POST','/approvals/{id}/cancel','approvals:create','ApprovalCancel','ApprovalResult',200,True,True)
route('POST','/approvals/{id}/submit','approvals:create','ApprovalCancel','ApprovalResult',200,True,True)
route('GET','/delegations',res='List:Delegation',notes='Only delegator/delegate membership grants are listed.')
route('POST','/delegations','delegations:write','delegationCommand','Delegation',201,True,True,notes='Scoped read, hierarchy-write and explicit approval capabilities, at most 30 days. Approval decisions retain delegator provenance and cannot approve a delegator request or reuse one authority across independent requirements. Must fit direct authority and recipient role ceiling. Chaining prohibited; source revocation is checked on every use.')
route('DELETE','/delegations/{id}','delegations:write','Reason','BooleanResult',200,True,True)
route('GET','/break-glass',res='List:Emergency',notes='Lists the authenticated memberâ€™s grants; independent reviewers use the audited grant reference.')
route('POST','/break-glass','break_glass:request','emergencyCommand','Emergency',201,True,True,notes='Designated senior role; 20-character reason; branch/department/team only; hierarchy:read or staff:read; 30â€“900 seconds. Exact independent BREAK_GLASS_ACCESS approval after activation; every use audited; explicit denies and tenant boundaries remain enforced.')
route('DELETE','/break-glass/{id}','break_glass:request','Reason','BooleanResult',200,True,True)
route('POST','/break-glass/{id}/review','break_glass:review','Reason','BooleanResult',200,True,True,notes='Independent reviewer only; immutable once completed; revokes access immediately.')
route('GET','/audit-events','audit:read',res='List:Audit',mfa=True)
# Section 4 canonical inventory graph; actual handler registrations are drift-tested.
node_kinds={'portfolios':('PORTFOLIO','portfolio'),'developments':('DEVELOPMENT','development'),'development-phases':('DEVELOPMENT_PHASE','development'),'parcels':('PARCEL','parcel'),'properties':('PROPERTY','property'),'buildings':('BUILDING','structure'),'blocks':('BLOCK','structure'),'floors':('FLOOR','structure'),'units':('UNIT','structure'),'room-types':('ROOM_TYPE','structure'),'rooms':('ROOM','structure'),'facilities':('FACILITY','structure'),'common-areas':('COMMON_AREA','structure'),'assets':('ASSET','assets')}
S['Geometry']=obj({'type':{'type':'string','enum':['Polygon','MultiPolygon']},'coordinates':{'type':'array','items':{}}},('type','coordinates'),True)
S['Attributes']=S.get('Attributes',{})
for name in ('InventoryCreate','InventoryImportRow','InventoryImportInput','SpaceGraphCommand'):
 if name not in S:raise RuntimeError('missing Section 4 input '+name)
S['InventoryCreate']['required']=['code','name','attributes']
S['InventoryPatch']['required']=['version','reason']
S['InventoryMove']['required']=['version','tree_version','reason','approval_id']
S['InventoryLifecycle']['required']=['version','tree_version','state','reason']
S['InventoryMembership']['required']=['version','tree_version','parent_id','parent_version','relation','remove','reason','approval_id']
S['InventoryMapping']['required']=['provider','external_id','source_reference','reason']
S['InventoryVerification']['required']=['version']
S['InventoryMedia']['required']=['version','media_id','purpose','reason']
S['ImportControl']['required']=['version','reason']
S['MigrationControl']['required']=['version','reason']
S['Node']['properties']['kind']={'type':'string','enum':[x[0] for x in node_kinds.values()]}
S['InventoryImportRow']['properties']['kind']=S['Node']['properties']['kind']
S['InventoryHierarchy']=obj({'root_id':typ('ids.ID'),'items':arr(ref('Node')),'active_counts_on_page':{'type':'object','additionalProperties':{'type':'integer'}},'limit':{'type':'integer'},'offset':{'type':'integer'}},('root_id','items'))
S['InventoryHistory']=obj({'id':typ('ids.ID'),'actor_id':typ('ids.ID'),'operation':{'type':'string'},'before':{'type':['object','null']},'after':ref('Node'),'created_at':typ('time.Time'),'correlation_id':{'type':'string'}})
S['MappingResult']=fields(object_type='string',mapping_id='ids.ID',node_id='ids.ID',provider='string',external_id='string',source_reference='string',version='int64')
S['MediaLink']=fields(media_link_id='ids.ID',media_id='ids.ID',purpose='string',provider_status='string',access_classification='string',checked_at='time.Time',version='int64')
S['SpaceGraphResult']=fields(space_graph_id='ids.ID',media_link_id='ids.ID',coordinate_system='string',spaces='[]InventorySpace',version='int64',created_at='time.Time',confirmed_by='ids.ID')
S['ImportJob']=obj({'import_id':typ('ids.ID'),'provider':{'type':'string'},'format':{'type':'string'},'branch_id':typ('ids.ID'),'status':{'type':'string'},'record_count':{'type':'integer'},'checkpoint':{'type':'integer'},'version':{'type':'integer'},'outcomes':{'type':'object','additionalProperties':{'type':'integer'}},'last_error':{'type':'string'},'created_at':typ('time.Time'),'updated_at':typ('time.Time')})
S['ImportRecordResult']=fields(kind='string',code='string',parent_key='string',parent_id='ids.ID',portfolio_ids='[]ids.ID',row_number='int',source_key='string',node_id='ids.ID',action='string',status='string',validation_errors='[]string',error_code='string',applied_version='int64')
S['ImportRecordResult']['properties']['applied_version']['type']=['integer','null']
S['ImportRecovery']=obj({'import_id':typ('ids.ID'),'items':arr({'type':'object','additionalProperties':True}),'policy':{'type':'string'},'limit':{'type':'integer'},'offset':{'type':'integer'}})
S['RecoveryResult']=fields(import_id='ids.ID',recovery_state='string',restored='int',reconciliation_tasks='int',remaining='int',version='int64')
for path,(kind,cap) in node_kinds.items():
 route('GET','/'+path,cap+':read',res='List:Node',notes='Bounded deterministic pagination; branch_id, state and q filters. Only current authorised resource scopes are returned.')
 route('POST','/'+path,cap+':write','InventoryCreate','Node',201,True,notes='Creates a DRAFT canonical identity; no legal authority or availability is inferred. Physical parents inherit context; portfolio memberships are distinct. Non-root types require a physical parent; rooms require a same-property room_type_id.')
 route('GET','/'+path+'/{id}',cap+':read',res='Node')
 route('PATCH','/'+path+'/{id}',cap+':write','InventoryPatch','Node',200,True,notes='Versioned metadata update. Previously activated structural changes require the controlled move workflow and downstream dependency evidence.')
for path in ('units','room-types','rooms','facilities'):
 route('GET','/properties/{id}/'+path,'structure:read',res='List:Node')
 route('POST','/properties/{id}/'+path,'structure:write','InventoryCreate','Node',201,True,notes='Explicit parent_id may identify a physical descendant of this property; cross-property attachment is rejected.')
route('GET','/developments/{id}/phases','development:read',res='List:Node')
route('POST','/developments/{id}/phases','development:write','InventoryCreate','Node',201,True)
route('GET','/inventory-nodes/{id}/hierarchy','structure:read',res='InventoryHierarchy')
S['InventorySummary']=obj({'root_id':typ('ids.ID'),'tree_version':typ('int64'),'visible_count':typ('int'),'counts_by_kind':{'type':'object','additionalProperties':typ('int')},'active_counts_by_kind':{'type':'object','additionalProperties':typ('int')},'counts_by_state':{'type':'object','additionalProperties':typ('int')}})
route('GET','/inventory-nodes/{id}/summary','structure:read',res='InventorySummary',notes='Counts only currently authorised resources, including collection membership. Bounded to 10000 nodes; larger migrations require operational review.')
route('GET','/inventory-nodes/{id}/history','structure:read',res='List:InventoryHistory')
route('POST','/inventory-nodes/{id}/move','inventory:restructure','InventoryMove','Node',200,True,True,notes='Exact independent INVENTORY_RESTRUCTURE approval, source and destination scope, snapshot versions and dependency safety. Approval operation is {node_id,command:<body without approval_id>}. Never-active draft subtrees need no external dependency assertion; prior-active structures fail closed without a complete current assertion.')
route('POST','/inventory-nodes/{id}/lifecycle','inventory:restructure','InventoryLifecycle','Node',200,True,True,notes='Activation requires current KYB, supported verified capacity and applicable property authority. Destructive prior-active transitions require exact approval and dependency assertions. Draft archival preserves canonical IDs; cascade must be explicit.')
route('POST','/inventory-nodes/{id}/relationships','inventory:restructure','InventoryMembership','Node',200,True,True,notes='Typed MEMBERSHIP or ASSOCIATES only; CONTAINS changes use move. Independent approval binds the exact node/command; group membership never replaces a physical parent. Optional previous_parent_id + previous_parent_version atomically transfers a collection membership; both portfolio scopes and subtree revisions are required.')
route('GET','/inventory-nodes/{id}/mappings','structure:read',res='List:MappingResult')
route('POST','/inventory-nodes/{id}/mappings','inventory:mappings','InventoryMapping','MappingResult',200,True,True,notes='Provider+object_type+external_id is tenant-unique. Remapping requires expected_node_id, mapping version, node_version/tree_version and previous_node_version/previous_tree_version plus exact INVENTORY_MAPPING_CHANGE approval, both resource scopes and applicable dependency assertions.')
route('GET','/inventory-nodes/{id}/verification','structure:read',res='VerificationProjection')
route('POST','/inventory-nodes/{id}/verification','inventory:verify','InventoryVerification','VerificationProjection',200,True,True,notes='Authenticated owning Verification case read-back. Property/parcel subject and domain must match. create_case uses a stable provider key; with evidence_media_id it attaches that Media evidence, submits the case and requests processing. Stale projection cannot authorize a newer structural version.')
route('GET','/inventory-nodes/{id}/media','structure:read',res='List:MediaLink')
route('POST','/inventory-nodes/{id}/media','inventory:media','InventoryMedia','MediaLink',200,True,True,notes='Authenticated Media metadata and explicit owner validation. Stores references/status only, no bytes. Supported purposes PHOTO, DOCUMENT, SURVEY, FLOOR_PLAN, DIGITAL_TWIN, WARRANTY.')
route('POST','/inventory-nodes/{id}/media/{link_id}/access','inventory:media',res='Access',mfa=True,notes='Fresh metadata read plus owning Media purpose-bound HTTPS URL; no URL or document bytes are stored; audited, no-store response.')
route('GET','/inventory-nodes/{id}/space-graphs','structure:read',res='List:SpaceGraphResult')
route('POST','/inventory-nodes/{id}/space-graphs','inventory:media','SpaceGraphCommand','SpaceGraphResult',201,True,True,notes='Operator-confirmed coordinates reference existing same-property canonical space IDs and a fresh READY floor-plan/digital-twin media link. No 3D generation or competing property graph.')
route('POST','/imports','imports:write','InventoryImportInput','ImportJob',202,True,True,notes='One MiB bounded structured JSON/CSV, maximum 1000 rows. No external URL/file fetching. Async preview does not mutate inventory; stable source keys, typed dependencies and exact provider IDs determine identity.')
route('GET','/imports','imports:read',res='List:ImportJob')
route('GET','/imports/{id}','imports:read',res='ImportJob')
route('GET','/imports/{id}/preview','imports:read',res='ImportJob')
route('GET','/imports/{id}/records','imports:read',res='List:ImportRecordResult')
for action in ('commit','pause','resume','cancel'):route('POST','/imports/{id}/'+action,'imports:write','ImportControl','ImportJob',200,True,True,notes='Current job version and reason; rechecks current membership/session/scopes. Partial execution requires explicit acceptance of validation errors; unexpected execution failures pause until partial continuation is reviewed. Resume uses the current authenticated initiator and durable checkpoint.')
route('GET','/imports/{id}/recovery-plan','imports:read',res='ImportRecovery')
route('POST','/imports/{id}/rollback','imports:write','ImportControl','RecoveryResult',200,True,True,notes='At most 20 reverse-order recovery actions per command. Repeat with new key/current version for further batches. Only unchanged never-active draft identities are restored/soft-archived. Changed versions, authority loss or acquired dependencies produce reconciliation tasks; mappings retain traceability, never delete valid data.')
# Annex D.25 assisted legacy migration (guest/customer history, historical stays, active/future reservations, folio/financial-history references, obligation references).
S['MigrationJob']=obj({'migration_id':typ('ids.ID'),'property_id':typ('ids.ID'),'family':{'type':'string','enum':['GUEST_HISTORY','RESERVATION_HISTORY','ACTIVE_RESERVATIONS','FOLIO_HISTORY_REFERENCES','OBLIGATION_REFERENCES']},'source_system':{'type':'string'},'format':{'type':'string'},'status':{'type':'string','enum':['PREVIEW_READY','RUNNING','PAUSED','COMPLETED','COMPLETED_WITH_ERRORS','CANCELLED','ROLLED_BACK']},'record_count':{'type':'integer'},'checkpoint':{'type':'integer'},'allow_partial':{'type':'boolean'},'records_digest':{'type':'string'},'approval_id':{'type':['string','null']},'version':{'type':'integer'},'last_error':{'type':'string'},'outcomes':{'type':'object','additionalProperties':{'type':'integer'}},'created_at':typ('time.Time'),'updated_at':typ('time.Time'),'completed_at':{'type':['string','null'],'format':'date-time'}})
S['MigrationCreated']=obj({'job':ref('MigrationJob'),'validation':ref('MigrationPreview')},['job','validation'],True)
S['MigrationRecord']=obj({'row_number':{'type':'integer'},'source_id':{'type':'string'},'status':{'type':'string','enum':['VALID','INVALID','DUPLICATE','ACCEPTED','REJECTED','ROLLED_BACK','ROLLBACK_BLOCKED']},'target_type':{'type':['string','null']},'target_id':{'type':['string','null']},'target_version':{'type':['integer','null']},'error_code':{'type':'string'},'detail':{'type':'object'},'payload':{'type':'object'}})
S['MigrationError']=obj({'id':typ('ids.ID'),'row_number':{'type':'integer'},'phase':{'type':'string','enum':['VALIDATION','EXECUTION','ROLLBACK']},'code':{'type':'string'},'field':{'type':'string'},'created_at':typ('time.Time')})
S['MigrationReconciliation']=obj({'migration_id':typ('ids.ID'),'family':{'type':'string'},'status':{'type':'string'},'received':{'type':'integer'},'pending':{'type':'integer'},'invalid':{'type':'integer'},'accepted':{'type':'integer'},'rejected':{'type':'integer'},'duplicates':{'type':'integer'},'rolled_back':{'type':'integer'},'rollback_blocked':{'type':'integer'},'balanced':{'type':'boolean'},'informational_reference_totals':arr({'type':'object'}),'legacy_price_variances':arr({'type':'object'}),'financial_authority':{'const':'INFORMATIONAL_ONLY'},'ledger_postings_created':{'const':0},'collections_or_settlements_created':{'const':0},'ledger_authority':{'const':'payment-service'}})
MIGRATION_NOTES='Families: GUEST_HISTORY (display name, language, lawful-basis reference, optional consents only), RESERVATION_HISTORY (past stays; read-only history, never inventory), ACTIVE_RESERVATIONS (future bookings created through the canonical quote/hold/commit reservation path as LEGACY, CONFIRMED under a guarantee responsibility, never paid; stock conflicts become rejected rows, never overbooking), FOLIO_HISTORY_REFERENCES and OBLIGATION_REFERENCES (informational references only, never ledger postings, collections or settlement outcomes; ledger import is Payment Service authority). Payment-card data and government ID numbers are rejected and never stored. (source_system, source_id) is unique per organisation and family: re-imports are idempotent duplicates. One MiB bounded JSON/CSV, maximum 1000 rows, no URL fetching.'
route('POST','/migrations/preview','imports:write','MigrationInput','MigrationPreview',200,notes='Dry run: validation report, duplicate detection and rollback plan inside a transaction that is always rolled back; nothing is persisted. '+MIGRATION_NOTES)
route('POST','/migrations','imports:write','MigrationInput','MigrationCreated',202,True,True,notes='Creates a validated PREVIEW_READY job with per-row migration_errors; nothing is imported until commit. Also requires the family capability (guests:write, reservations:write, folios:write or finance:write). '+MIGRATION_NOTES)
route('GET','/migrations','imports:read',res='List:MigrationJob')
route('GET','/migrations/{id}','imports:read',res='MigrationJob')
route('GET','/migrations/{id}/records','imports:read',res='List:MigrationRecord')
route('GET','/migrations/{id}/errors','imports:read',res='List:MigrationError')
route('GET','/migrations/{id}/reconciliation','imports:read',res='MigrationReconciliation',notes='Counts received/accepted/rejected/duplicates/rolled back, informational reference totals by currency and legacy-vs-canonical price variances. Asserts no ledger postings, collections or settlements were created.')
route('POST','/migrations/{id}/commit','imports:write','MigrationControl','MigrationJob',200,True,True,notes='Current version and reason. Invalid rows require allow_partial. ACTIVE_RESERVATIONS additionally requires an independent COMMERCIAL_MIGRATION_COMMIT approval (reservations:approve) bound to {migration_job_id, family, records_digest}. Execution is asynchronous, leased and checkpointed; each batch commits its rows and checkpoint atomically.')
for action in ('pause','resume','cancel'):route('POST','/migrations/{id}/'+action,'imports:write','MigrationControl','MigrationJob',200,True,True,notes='Current version and reason; resume continues after the durable checkpoint with the current authenticated initiator. A row failure without allow_partial pauses the job for review.')
route('POST','/migrations/{id}/rollback','imports:write','MigrationControl','MigrationReconciliation',200,True,True,notes='Compensating rollback in reverse row order, audited: imported future reservations are cancelled through the canonical cancellation path (reservations:cancel) only while unchanged and outside the cancellation-penalty window; guests are archived only while unchanged and unreferenced; history rows are removed only while unreferenced. Anything else becomes ROLLBACK_BLOCKED with a migration_errors entry.')
# Request examples are syntactically representative, not seeded demo records.
from business_commercial_routes import register_commercial, commercial_examples,commercial_queries
register_commercial(ROOT,S,route,obj,arr,ref,typ)
from business_operational_routes import register_operations,operational_examples,operational_queries
register_operations(ROOT,S,route,obj,arr,ref,typ)
S['ProjectGrant']=fields(contractor_company_id='ids.ID',id='ids.ID',source_domain='string',property_id='ids.ID',project_id='ids.ID',approval_id='ids.ID',contract_id='ids.ID',contractor_account_id='ids.ID',inspector_account_id='ids.ID',version='int64',scope='string',currency='string',budget_minor='int64',expires_at='time.Time',state='string',digest='string')
S['ProjectGrant']['properties']['approval_id']['type']=['string','null']
S['ProjectGrant']['properties']['source_domain']={'const':'business-operations'}
S['ProjectGrant']['properties']['design_appointment_id']={'type':'string','format':'uuid','example':UID}
S['ProjectGrant']['properties']['design_digest']={'type':'string','description':'Digest of the completed design appointment and report bound to this property.'}
S['ProjectEquipment']=fields(equipment_id='ids.ID',listing_version='int64',starts_at='time.Time',deadline='time.Time',rental_tax_minor='int64',rental_deposit_minor='int64')
S['ProjectHireRef']=fields(grant_id='ids.ID',contract_id='ids.ID',line_id='ids.ID',schedule_digest='string')
S['ProjectHireReceipt']=fields(agreement_digest='string',invoice_digest='string',usage_minutes='int64',refunded_deposit_minor='int64')
S['ProjectLine']=fields(equipment='ProjectEquipment',id='ids.ID',kind='string',specification='string',quantity='string',unit='string',ceiling_minor='int64')
S['ProjectLine']['properties']['invoice_required']={'type':'boolean','description':'Require three-way matching for every material purchase order before handover.'}
S['ProjectInvoiceMatch']=fields(order_id='ids.ID',invoice_id='ids.ID',amount_minor='int64',quantity='string',digest='string',receipt_digest='string')
S['ProjectLine']['properties']['type_id']={'type':'string','format':'uuid','example':UID}
S['ProjectWorkmanship']=fields(warranty_id='ids.ID',booking_id='ids.ID',terms='string',starts_at='time.Time',ends_at='time.Time')
S['ProjectWorkmanship']['required']=list(S['ProjectWorkmanship']['properties'])
S['ProjectLineOutcome']=fields(workmanship='ProjectWorkmanship',hire='ProjectHireReceipt',line_id='ids.ID',request_id='ids.ID',amount_minor='int64',evidence_digest='string',booking_id='ids.ID',received_orders='int',consumed='string',waste='string',loss='string',returned='string')
S['ProjectLineOutcome']['properties']['invoice_matches']=arr(ref('ProjectInvoiceMatch'))
S['ProjectOutcome']=fields(grant_id='ids.ID',contract_id='ids.ID',schedule_digest='string',lines='[]ProjectLineOutcome',supply_total_minor='int64',currency='string',digest='string')
S['ProjectHandover']=fields(id='ids.ID',version='int64',state='string',contractor_account_id='ids.ID',summary='string',inspector_account_id='ids.ID',finding='string',outcome='ProjectOutcome',digest='string')
S['DefectAuthority']=fields(organization_id='string',grant_id='ids.ID',contract_id='ids.ID',grant_digest='string',schedule_digest='string',acceptance_id='ids.ID',handover_digest='string')
S['ProjectDefectInput']=fields(reference='ids.ID',acceptance_id='ids.ID',handover_digest='string',issue='string')
S['ProjectDefect']=fields(report='ProjectDefectInput',version='int64',state='string',remedy='*string',finding='*string',digest='string')
S['ProjectDefects']=fields(scope='DefectAuthority',items='[]ProjectDefect')
S['ProjectAftercareInput']=fields(acceptance_id='ids.ID',digest='string',cleaning_id='ids.ID',schedule_id='ids.ID')
S['ProjectAftercare']=fields(project_authorization_id='ids.ID',property_id='ids.ID',linked_at='time.Time',work='ProjectAftercareInput',cleaning_state='string',schedule_state='string',interval_days='int',next_due_on='string',latest_occurrence_id='*ids.ID',latest_due_on='*string',latest_occurrence_state='*string')
S['ProjectReceipt']=fields(handover='ProjectHandover',acceptance_id='ids.ID',accepted_at='time.Time')
S['ProjectOutcome']['properties']['design_digest']={'type':'string','description':'Approved design digest, if supplied.'}
S['ProjectPhoto']=fields(request_id='ids.ID',booking_id='ids.ID',report_digest='string',phase='string',index='int')
S['ProjectPhotoLink']=fields(url='string',expires_at='time.Time')
S['ProjectVariation']=fields(previous_digest='string',reason='string')
S['ProjectSchedule']=fields(variation='ProjectVariation',grant='ProjectGrant',boq_version='int64',lines='[]ProjectLine',digest='string')
for model in ('ProjectGrant','ProjectLine','ProjectVariation','ProjectSchedule','ProjectEquipment','ProjectHireRef','ProjectHireReceipt'):
 S[model]['required']=[name for name in S[model]['properties'] if name not in ('variation','invoice_required','equipment','contractor_company_id','design_appointment_id','design_digest')]
S['SupplyAwardRef']=fields(request_id='ids.ID',line_id='ids.ID',request_version='int64',bid_id='ids.ID',bid_version='int64',offer_digest='string')
S['RFQLineInput']=fields(type_id='ids.ID',specification='string',quantity='string',unit='string',allowed_brands='[]string',allowed_grades='[]string',due_at='time.Time')
S['SupplyRFQLine']=fields(id='ids.ID',type_id='ids.ID',specification='string',quantity='string',unit='string',allowed_brands='[]string',allowed_grades='[]string',due_at='time.Time')
S['SupplyReplacement']=fields(asset_id='ids.ID',version='int64')
S['RFQProposal']=fields(replacement='SupplyReplacement',property_id='ids.ID',source_version='int64',budget_id='ids.ID',budget_line_no='int',region='string',budget_minor='int64',deadline='time.Time',invite='[]ids.ID',lines='[]RFQLineInput')
S['SupplyRFQ']=fields(replacement='SupplyReplacement',id='ids.ID',organisation_id='ids.ID',property_id='ids.ID',source_version='int64',budget_id='ids.ID',budget_line_no='int',approval_id='ids.ID',region='string',budget_minor='int64',deadline='time.Time',invite='[]ids.ID',lines='[]SupplyRFQLine',digest='string')
S['SupplyOffer']=fields(rfq='SupplyAwardRef',seller_id='ids.ID',product_id='ids.ID',variant_id='ids.ID',product_version='int64',unit='string',quantity='string',unit_minor='int64',tax_per_unit_minor='int64',shipping_per_unit_minor='int64',brand='string',grade='string',lead_days='int',warranty='string',terms='string',expires_at='time.Time',due_at='time.Time')
S['SupplyRFQStatus']=fields(request_id='ids.ID',source_digest='string',state='string',version='int64',committed_minor='int64',offers='[]SupplyOffer')
S['CorporateRFQ']=fields(grant='SupplyRFQ',state='string',version='int64',supplier='SupplyRFQStatus',observed_at='time.Time')
S['RFQApproval']=fields(version='int64',digest='string',approval_id='ids.ID')
for model in ('SupplyReplacement','RFQProposal','RFQApproval','SupplyAwardRef','RFQLineInput'):
 S[model]['required']=[name for name in S[model]['properties'] if name not in ('allowed_brands','allowed_grades','replacement')]
S['ManagedTerms']=fields(wholesale_price_book_id='*ids.ID',project_hire='ProjectHireRef',rental_tax_minor='int64',rental_deposit_minor='int64',rfq='SupplyAwardRef',claim_kind='string',delivery_digest='string',goods_tax_minor='int64',property_type='string',source_version='int64',unit_id='ids.ID',listing_id='ids.ID',listing_version='int64',amount_minor='int64',currency='string',deadline='time.Time',variant_id='ids.ID',unit='string',quantity='string',region='string',scope='string',starts_at='time.Time',duration_units='int64',original_command_id='ids.ID')
S['SupplyOrigin']=fields(protected_allocation_id='*ids.ID',order_id='ids.ID',assignment_id='ids.ID',source_digest='string')
S['SupplyRentalAuthority']=fields(principal_id='ids.ID',approval_id='ids.ID',intent_id='ids.ID',allocation_id='ids.ID',invoice_digest='string')
S['ManagedGrant']=fields(rental_authority='SupplyRentalAuthority',command_id='ids.ID',assignment_id='ids.ID',property_id='ids.ID',manager_id='ids.ID',actor_id='ids.ID',approval_id='ids.ID',action='string',digest='string',terms='ManagedTerms')
S['SupplyDecision']=fields(usage_minutes='int64',id='ids.ID',action='string',version='int64',digest='string',reason='string')
S['ManagedGrant']['properties']['claim_origin']=ref('SupplyOrigin')
S['ManagedGrant']['properties']['decision']=ref('SupplyDecision')
S['SupplyDelivery']=fields(id='ids.ID',digest='string',reference='string',quantity='string',dispatched_at='time.Time',decision='string',decided_at='time.Time',reason='string')
S['SupplyQuoteLine']=fields(kind='string',description='string',brand='string',grade='string',quantity='int64',unit='string',unit_minor='int64')
S['SupplyQuote']=fields(id='ids.ID',request_id='ids.ID',revision='int64',digest='string',demand='any',assessment='string',scope='string',warranty_terms='string',exclusions='string',warranty_days='int64',crew_size='int64',time_zone='string',starts_at='time.Time',valid_until='time.Time',duration_minutes='int64',total_minor='int64',currency='string',lines='[]SupplyQuoteLine')
S['SupplyRentalTerms']=fields(agreement_digest='string',equipment_id='ids.ID',listing_version='int64',starts_at='time.Time',duration_units='int',rent_minor='int64',deposit_minor='int64')
S['SupplyInvoice']=fields(wholesale_price_book_id='*ids.ID',rental='SupplyRentalTerms',order_id='ids.ID',command_id='ids.ID',source_digest='string',delivery_digest='string',amount_minor='int64',tax_minor='int64',fee_minor='int64',currency='string',policy_id='ids.ID',policy_version='string',requires_custody='bool',expires_at='time.Time',digest='string')
S['SupplyCheckout']=fields(version='int64',digest='string',email='string')
S['SupplyCheckout']['required']=list(S['SupplyCheckout']['properties'])
S['SupplyPayment']=fields(intent_id='ids.ID',amount_minor='int64',currency='string',state='string',settlement_state='string',funding_confirmed='bool',refunded_minor='int64',reversed_minor='int64')
S['SupplyAllocation']=fields(allocation_id='ids.ID',version='int',seller_minor='int64',released_minor='int64')
S['SupplyPayment']['properties']['allocation']=ref('SupplyAllocation')
S['SupplyPayment']['properties']['review_required']=typ('bool')
S['SupplyCheckoutResult']=copy.deepcopy(S['SupplyPayment'])
S['SupplyCheckoutResult']['properties']['checkout_url']=typ('string')
S['SupplyClaimEvent']=fields(request_id='ids.ID',version='int64',kind='string',action='string',state='string',reason='string',reference='string',previous_digest='string',at='time.Time',digest='string')
S['SupplyStatus']=fields(delivery_digest='string',claim_history='[]SupplyClaimEvent',invoice='SupplyInvoice',id='ids.ID',command_id='ids.ID',source_digest='string',state='string',version='int64',warranty_days='int64',deliveries='[]SupplyDelivery',quote='SupplyQuote',booking_id='ids.ID',remaining='string')
S['SupplyHandover']=fields(assignment_id='ids.ID',manager_id='ids.ID',permission_version='int64',expires_at='time.Time')
S['SupplyHandoverInput']=fields(version='int64',digest='string',action='string',target='SupplyHandover')
S['SupplyOrder']=fields(handover='SupplyHandover',payment_approval_id='ids.ID',payment_digest='string',payment='SupplyPayment',id='ids.ID',version='int64',property_id='ids.ID',action='string',terms='ManagedTerms',digest='string',state='string',direct='bool',budget_id='ids.ID',provider='SupplyStatus',pending='SupplyDecision',observed_at='time.Time')
S['SupplyVisit']=fields(command_id='ids.ID',request_id='ids.ID',booking_id='ids.ID',source_digest='string',version='int64',state='string',starts_at='time.Time',ends_at='time.Time',report_digest='string',report_detail='string',before_count='int',after_count='int')
S['SupplyVisit']['properties']['delay']=fields(version='int64',revision='int64',reason='string',estimated_arrival='time.Time',reported_at='time.Time')
S['SupplyFeedbackInput']=fields(kind='string',version='int64',report_digest='string',detail='string',reason='string',independent='bool',parent_id='ids.ID')
S['SupplyFeedbackInput']['properties']['kind']['enum']=['REVIEW','COMPLAINT','APPEAL']
S['SupplyFeedbackInput']['properties']['dimensions']={'type':'object','additionalProperties':{'type':'integer','minimum':1,'maximum':5}}
S['SupplyFeedbackInput']['required']=['kind','version','detail']
S['SupplyFeedbackItem']=fields(id='ids.ID',kind='string',state='string',reason='string',parent_id='ids.ID',admin_case_id='ids.ID',created_at='time.Time',decided_at='time.Time')
S['SupplyFeedbackReceipt']=fields(version='int64',report_digest='string',command_id='ids.ID',request_id='ids.ID',booking_id='ids.ID',source_digest='string')
S['SupplyFeedbackReceipt']['properties']['items']=arr(ref('SupplyFeedbackItem'))
S['SupplyVisitPhoto']=fields(report_digest='string',phase='string',index='int')
S['SupplyVisitCommand']=fields(action='string',version='int64',code='string',detail='string',report_digest='string',entry_directions='string',contact_role='string')
S['SupplyVisitCommand']['properties']['entry_directions']['maxLength']=220
S['SupplyVisitCommand']['properties']['contact_role']['enum']=['FRONT_DESK','SITE_OFFICE','SECURITY_POST','DUTY_MANAGER']
S['SupplyVisitCommand']['properties']['action']['enum']=['AUTHORIZE','REVOKE','ACCEPT','REWORK','NO_SHOW']
S['SupplyVisitCommand']['required']=['version','action']
S['SupplyVisitReceipt']=fields(id='ids.ID',version='int64',state='string')
S['SupplyOrder']['properties']['last_visit_decision']=ref('SupplyVisitReceipt')
S['SupplyOrders']=fields(items='[]SupplyOrder')
S['CorporateRFQs']=fields(items='[]CorporateRFQ')
S['SupplyCatalogue']=fields(items='[]any')
S['ManagedTerms']['required']=['listing_id','listing_version','source_version','amount_minor','currency','deadline']
route('POST','/supply/rfqs','finance:write','RFQProposal','CorporateRFQ',201,True,True,notes='Requires property maintenance:write. Propose a stock RFQ for one to ten sellers and one to ten lines. Publication commits no money.')
route('GET','/supply/rfqs/{id}','finance:read',res='CorporateRFQ',notes='Read last observed private seller offers. Requires property maintenance:read.')
route('POST','/supply/rfqs/{id}/approve','finance:approve','RFQApproval','CorporateRFQ',200,True,True,notes='Requires property maintenance:write and commercial approval bound to the exact PUBLISH operation, tender digest, version and ceiling.')
route('POST','/supply/rfqs/{id}/reconcile','finance:write','BusinessSupplyRefresh','CorporateRFQ',200,True,True,notes='Publish an approved tender and refresh signed bids. Attach the exact rfq object to purchase request terms for each separate award approval.')
route('GET','/supply/catalogue','maintenance:read',res='SupplyCatalogue',notes='Read products, services, equipment, vendors or public wholesale prices for an authorized property. For wholesale purchases, approve the returned wholesale_price_book_id and the exact quantity, unit and total.')
route('GET','/supply/orders/{id}/visit/feedback','finance:write',res='SupplyFeedbackReceipt',mfa=True,notes='Read actor-specific feedback receipts, case references and decisions. Requires maintenance:write at the property.')
route('POST','/supply/orders/{id}/visit/feedback','finance:write','SupplyFeedbackInput','SupplyFeedbackReceipt',202,True,True,notes='Submit REVIEW, COMPLAINT or APPEAL against the booking version and report digest. Requires maintenance:write. The supplier verifies work and moderates independently.')
route('GET','/supply/orders/{id}/visit','finance:write',res='SupplyVisit',mfa=True,notes='Read booked work and the exact submitted report. Requires maintenance:write at the property.')
route('POST','/supply/orders/{id}/visit/evidence','finance:write','SupplyVisitPhoto','ProjectPhotoLink',200,False,True,notes='Review a BEFORE or AFTER photo for the current report digest by zero-based index. Requires maintenance:write.')
route('POST','/supply/orders/{id}/visit','finance:write','SupplyVisitCommand','SupplyVisitReceipt',200,True,True,notes='Requires maintenance:write at the property. Use a single-use entry code for AUTHORIZE. Optionally pair entry_directions and contact_role for the active lead until check-in or expiry. Omit names, passwords and contact details. ACCEPT and REWORK require a report digest, detail and maintenance:approve. NO_SHOW requires detail.')
route('GET','/supply/rfqs','finance:read',res='CorporateRFQs',notes='Read approved and proposed tender history in the authorized property scope.')
for suffix in ('rentals','service-bookings','returns','warranties'):
 route('GET','/supply/'+suffix,'finance:read',res='SupplyOrders',notes='Requires property maintenance:read. Read scoped '+suffix+' through the latest signed order observations.')
route('GET','/supply/orders','finance:read',res='SupplyOrders',notes='Requires property maintenance:read. Page through orders by ID cursor.')
route('GET','/supply/orders/{id}','finance:read',res='SupplyOrder',notes='Review last known provider receipt, exact delivery and quotation history.')
route('POST','/supply/purchase-requests','finance:write','BusinessSupplyRequest','SupplyOrder',201,True,True,notes='Requires maintenance:write and the active inventory property version and budget line. Propose a purchase, service or rental. Use SUPPLY_RETURN for a zero-amount RETURN or WARRANTY claim linked to the accepted original command, delivery digest and supplier receipt version.')
route('POST','/supply/orders/{id}/handover','finance:approve','SupplyHandoverInput','SupplyOrder',200,True,True,notes='GRANT or REVOKE status visibility for the named replacement assignment. Requires maintenance:write and recent MFA.')
route('POST','/supply/orders/{id}/approve','finance:approve','BusinessSupplyReview','SupplyOrder',200,True,True,notes='AUTHORIZE, ACCEPT_QUOTE and PAY require an independent COMMERCIAL_EXPENSE_APPROVAL bound to the exact digest, action, order and version. ACCEPT and DISPUTE require the exact delivery or seller remedy digest. CANCEL is available before dispatch or hire invoicing. CONFIRM_RENTAL requires the approved invoice digest and protected funding. RETURN_RENTAL records usage_minutes and a reason against that invoice.')
route('POST','/supply/orders/{id}/checkout','finance:write','SupplyCheckout','SupplyCheckoutResult',200,True,True,notes='Use the approved delivery invoice digest. Requires recent MFA and maintenance:write.')
route('GET','/supply/orders/{id}/payment','finance:read',res='SupplyPayment',notes='Read back the exact locked invoice and collection through Payment.')
route('POST','/supply/orders/{id}/reconcile','finance:write','BusinessSupplyRefresh','SupplyOrder',200,True,True,notes='Forward durable approvals, read the authorized provider outcome and request a supplier allocation only after verified settlement.')
assignment='/provider-assignments/{id}'
S['AssetServiceReport']=fields(asset_id='ids.ID',version='int64',fault='string',service='string',checklist='string',part='string',part_serial='string',batch='string',recommendation='string',estimated_minor='int64',next_due='time.Time')
S['AssetVisit']=fields(recorded_at='time.Time',report='AssetServiceReport')
S['AssetHistory']=fields(asset_id='ids.ID',job_id='ids.ID',request_id='ids.ID',version='int64',name='string',model='string',serial='string',installed_on='string',manufacturer_warranty_until='string',currency='string',job_state='string',warranty_reference='string',warranty_state='string',workmanship_until='string',claim_state='string',record_digest='string',history='[]AssetVisit',repeated_fault='bool')
route('GET',assignment+'/asset-service','maintenance:read',res='AssetHistory',notes='Read technical service history for an assigned asset within the authorized property.')
route('POST',assignment+'/payment-approval','finance:approve','MaintenanceCollectionApproval','MaintenanceBinding',201,True,True,notes='Verified work order and completed Artisan assignment with maintenance:approve. Creates one immutable approval per work order.')
route('POST',assignment+'/checkout','finance:write','MaintenanceCheckout','PaymentIntent',200,True,True,notes='Locks the exact maintenance approval and creates one collection via Payment.')
route('GET',assignment+'/payment','finance:read',res='MaintenancePayment',notes='Read the assigned maintenance collection, settlement, pending refund status and confirmed refund from the signed Payment receipt.')
authority='/project-authorizations'
route('GET',authority+'/{id}/handover/defects','finance:read',res='ProjectDefects',notes='Read up to 100 current construction defects. Requires projects:read and a current property approval. Page using the previous last reference.')
route('POST',authority+'/{id}/handover/defects','finance:read','ProjectDefectInput','ProjectDefects',200,True,True,notes='Report a general defect against an accepted handover. Requires projects:write and recent MFA. This does not reopen spending.')
route('GET',authority+'/{id}/defect-authority','Signed Professional Services only',res='DefectAuthority',notes='Check live approvals for an accepted handover without reopening supply.')
R[-1].update(path='/internal/v1/business-supply'+authority+'/{id}/defect-authority',transport='internal',handler='projectDefectAuthority')
route('GET',authority+'/{id}/handover/aftercare','finance:read',res='ProjectAftercare',notes='Read current cleaning and preventive work including the last worker-generated occurrence. Requires projects, housekeeping and maintenance read access for this property.')
route('POST',authority+'/{id}/handover/aftercare','finance:read','ProjectAftercareInput','ProjectAftercare',201,True,True,notes='Link the accepted handover to new DEEP_CLEAN and active preventive records for this property. Requires projects, housekeeping and maintenance write access. No spending authority is created.')
route('POST',authority,'finance:write','ProjectAuthorityProposal','ProjectGrant',201,True,True,notes='Requires property projects:write and an active budget line for this property. Creates a pending proposal.')
route('GET',authority+'/{id}/handover','finance:read',res='ProjectReceipt',notes='Requires property projects:read. Read live independent findings or historical acceptance.')
route('POST',authority+'/{id}/handover/evidence','finance:read','ProjectPhoto','ProjectPhotoLink',notes='Requires property projects:read and a live inspected handover before acceptance. Use the matching report digest, BEFORE or AFTER and a zero-based index 0 to 7. Never store the signed URL.')
route('POST',authority+'/{id}/handover','finance:approve','ProjectAuthorityDecision','ProjectReceipt',200,True,True,notes='Requires property projects:write and COMMERCIAL_EXPENSE_APPROVAL bound to the exact handover digest, grant, budget, line and actual supply total. Use the reviewed handover version.')
for action in ('approve','schedule','revoke'):
 route('POST',authority+'/{id}/'+action,'finance:approve','ProjectAuthorityDecision','ProjectSchedule' if action=='schedule' else 'ProjectGrant',200,True,True,notes='Requires property projects:write. '+('Withdraw current authority by exact grant digest and version.' if action=='revoke' else 'Consume an independent COMMERCIAL_EXPENSE_APPROVAL for the precise digest and line. Use the BOQ version for schedule and the pending grant version for approve.'))
for part,model in [('/{id}','ProjectGrant'),('/{id}/schedule','ProjectSchedule')]:
 route('GET',authority+part,'finance:read',res=model,notes='Requires property projects:read. Schedule reads return the reviewed BOQ for approval or the approved copy.')
 route('GET',authority+part,'Signed Professional Services only',res=model,notes='The project identifies the owning organisation. Optional delegation must agree. Only active approved grants and exact approved schedules are served.')
 R[-1].update(path='/internal/v1/business-supply'+authority+part,transport='internal',handler='projectRead')


def example(schema,depth=0):
 if depth>20:return {}
 if "example" in schema:return copy.deepcopy(schema["example"])
 if "enum" in schema:return copy.deepcopy(schema["enum"][0])
 if 'const'in schema:return copy.deepcopy(schema['const'])
 if 'oneOf'in schema:return example(schema['oneOf'][0],depth+1)
 if 'anyOf'in schema:return example(schema['anyOf'][0],depth+1)
 if '$ref'in schema:return example(S[schema['$ref'].split('/')[-1]],depth+1)
 t=schema.get('type','object');t=t[0] if isinstance(t,list) else t
 if t=='object':return {k:example(v,depth+1) for k,v in schema.get('properties',{}).items() if k in schema.get('required',schema.get('properties',{}))}
 if t=='array':return [example(schema['items'],depth+1)]
 if t=='boolean':return True
 if t=='integer':return max(1,schema.get('minimum',1))
 if t=='number':return 1.0
 return schema.get('example',schema.get('enum',['example'])[0])
S['Node']['example']={'id':UID,'organisation_id':UID,'branch_id':UID,'tree_version':1,'parents':[],'kind':'PROPERTY','non_sellable':False,'code':'PROPERTY-001','name':'Example Property','state':'DRAFT','timezone':'Africa/Lagos','currency':'NGN','policy_code':'STANDARD','policy_version':1,'attributes':{'classification':'RESIDENTIAL_BUILDING'},'version':1,'created_at':DATE,'updated_at':DATE,'created_by':UID,'updated_by':UID,'verification':{'status':'UNVERIFIED'}}
S['Attributes']['example']={'classification':'RESIDENTIAL_BUILDING'}
S['Access']['example']={'url':'https://media.example.test/temporary-authorised-reference','expires_at':DATE}
S['Error']=obj({'error':obj({'code':{'type':'string'},'message':{'type':'string'},'request_id':{'type':'string'}},('code','message'))},('error',))
# Fix parser name collision: Evidence request and response share the same key.
S['EvidenceResponse']=fields(evidence_id='ids.ID',media_id='ids.ID',evidence_type='string')
for r in R:
 if r['response']=='Evidence':r['response']='EvidenceResponse'
# Provider case contract includes a nested subject.
S['Case']=obj({'verification_id':typ('ids.ID'),'verification_type':{'type':'string'},'subject':ref('Subject'),'status':{'type':'string'},'reason_code':{'type':'string'},'decided_at':{'type':['string','null'],'format':'date-time'},'expires_at':{'type':['string','null'],'format':'date-time'},'updated_at':typ('time.Time'),'supersedes_verification_id':typ('ids.ID')})
for n in ('Tokens','LoginResult','Enrolment','Registered','Policy','View','Decision','Level','Subject'):
 if n not in S:raise RuntimeError('missing actual Go schema '+n)
# Representative safe request examples; IDs are placeholders for real created records.
EXAMPLES={
 'Registration':{'email':'owner@example.test','password':'{{business_password}}','display_name':'Business Owner','organisation_name':'Example Business'},
 'hierarchyCommand':{'name':'Regional office'},
 'roleCommand':{'name':'Branch Reader','capabilities':['hierarchy:read','staff:read']},
 'policyCommand':{'action':'STAFF_ROLE_CHANGE','risk':'HIGH','scope_kind':'COMPANY','levels':[{'capability':'staff:approve','count':1,'require_mfa':True}]},
 'approvalCommand':{'action':'STAFF_ROLE_CHANGE','risk':'HIGH','scope_kind':'COMPANY','operation':{'resource':'role_template','name':'Branch Reader','capabilities':['hierarchy:read','staff:read']},'reason':'Independent review of staff role configuration'},
 'decisionCommand':{'version':1,'level':0,'outcome':'APPROVED','reason':'Supporting evidence reviewed'},
 'invitationCommand':{'email':'staff@example.test','role_id':UID,'scope_kind':'BRANCH','scope_id':UID,'kind':'EMPLOYEE','grants':[{'capability':'hierarchy:read','scope_kind':'BRANCH','scope_id':UID,'inherit':True}],'reason':'Staff onboarding for assigned branch'},
 'delegationCommand':{'delegate_membership_id':UID,'grant':{'capability':'hierarchy:read','scope_kind':'BRANCH','scope_id':UID,'inherit':True,'expires_at':'2026-10-31T12:00:00Z'},'reason':'Temporary absence cover'},
 'emergencyCommand':{'scope_kind':'BRANCH','scope_id':UID,'capabilities':['hierarchy:read'],'reason':'Emergency incident requires limited branch inspection','duration_seconds':300},
 'CapacityDeclare':{'code':'PROPERTY_MANAGEMENT'},
 'CapacityRestrict':{'version':1,'status':'SUSPENDED','reason':'Compliance investigation'},
 'Pack':{'code':'MANAGEMENT_OPERATIONS','required_capacities':['PROPERTY_MANAGEMENT'],'enabled':True},
 'Lifecycle':{'version':1,'state':'CLOSURE_PENDING','reason':'Business closure requested'},
 'Reason':{'reason':'Independent security review completed'},
 'ApprovalCancel':{'version':1,'reason':'Requester withdrew the proposed operation'},
 'staffPatch':{'version':1,'status':'SUSPENDED','reason':'Immediate security containment'},
 'enrolMFABody':{'password':'{{business_password}}','kind':'TOTP'},
 'ProfilePatch':{'version':1,'registered_name':'Example Business Limited','registration_number':'EXAMPLE-001','jurisdiction':'NG','currency':'NGN','timezone':'Africa/Lagos'},
}
EXAMPLES.update({
 'InventoryCreate':{'branch_id':UID,'code':'PROPERTY-001','name':'Example Property','attributes':{'classification':'RESIDENTIAL_BUILDING','address':'Example business address'}},
 'InventoryPatch':{'version':1,'name':'Revised property name','reason':'Approved metadata correction'},
 'InventoryMove':{'version':1,'tree_version':1,'parent_version':1,'parent_id':UID,'detach':False,'reason':'Reviewed physical hierarchy correction','approval_id':UID},
 'InventoryLifecycle':{'version':1,'tree_version':1,'state':'ACTIVE','cascade':False,'reason':'Verified operating prerequisites satisfied'},
 'InventoryMembership':{'version':1,'tree_version':1,'parent_version':1,'parent_id':UID,'relation':'MEMBERSHIP','remove':False,'reason':'Reviewed portfolio association','approval_id':UID},
 'InventoryMapping':{'provider':'legacy-pms','external_id':'PROPERTY-42','source_reference':'approved-import-2026','reason':'Preserve legacy canonical identity'},
 'InventoryVerification':{'version':1,'verification_id':UID,'create_case':False},
 'InventoryMedia':{'version':1,'media_id':UID,'purpose':'FLOOR_PLAN','reason':'Link approved physical floor plan'},
 'SpaceGraphCommand':{'version':1,'media_link_id':UID,'coordinate_system':'LOCAL_METRES','spaces':[{'node_id':UID,'label':'Confirmed physical room','points':[[0,0,0],[5,0,0],[5,4,0],[0,4,0]]}],'confirmed':True,'reason':'Operator confirms source-space correspondence'},
 'InventoryImportInput':{'branch_id':UID,'provider':'legacy-pms','format':'JSON','records':[{'source_key':'property-42','kind':'PROPERTY','create':{'code':'PROP-42','name':'Imported Property','attributes':{'classification':'HOTEL'}}}]},
 'ImportControl':{'version':1,'allow_partial':False,'reason':'Reviewed migration lifecycle operation'},
 'MigrationInput':{'property_id':UID,'family':'GUEST_HISTORY','source_system':'legacy-pms','format':'JSON','records':[{'source_id':'guest-1001','display_name':'Ada Legacy','language':'en','lawful_basis_reference':'contract:legacy-pms-terms-v3'}]},
 'MigrationControl':{'version':1,'allow_partial':False,'reason':'Reviewed assisted migration step'},
})
EXAMPLES.update({
 'CommercialPoolCreate':{'property_id':UID,'node_id':UID,'name':'Verified apartment nightly stock','member_ids':[UID]},
 'CommercialProductCreate':{'property_id':UID,'node_id':UID,'pool_id':UID,'rate_plan_id':UID,'name':'Apartment nights','min_guests':1,'max_guests':2,'policy_code':'STANDARD','policy_version':1,'channels':[]},
 'CommercialQuoteCommand':{'product_id':UID,'date_from':'2026-12-01','date_to':'2026-12-03','adults':2,'children':0,'quantity':1,'channel':''},
 'CommercialStateChange':{'version':1,'state':'ACTIVE','reason':'Verified prerequisites independently reviewed'},
 'CommercialChannelCreate':{'property_id':UID,'provider_code':'COSMICFORGE_MARKETPLACE','provider_account_id':'operator-configured-provider-account','reason':'Configure a signed supply integration'},
 'CommercialMappingPreview':{'version':1,'entries':[{'kind':'PROPERTY','external_id':'external-property-42','canonical_id':UID,'canonical_version':1,'expected_mapping_version':0}],'reason':'Inspect actual provider object ownership before confirmation'},
 'CommercialConflictDecision':{'version':1,'action':'RECONCILE','reason':'Read back the immutable provider command after investigation','approval_id':UID},
 'CommercialFieldAuthority':{'field':'title','mode':'MANUAL_OVERRIDE','value':'Reviewed channel title','source_reference':'operator:review-42','expires_at':'2026-11-15T12:00:00Z','version':0,'reason':'Apply independently reviewed channel text','approval_id':UID},
})
EXAMPLES.update(commercial_examples(UID))
EXAMPLES.update(operational_examples(UID))
EXAMPLES['ProjectAuthorityProposal']=dict(property_id=UID,budget_id=UID,budget_line_no=1,contractor_account_id=UID,inspector_account_id=UID[:-1]+'2',scope='Garage refurbishment',currency='NGN',budget_minor=70000,expires_at='2027-01-03T00:00:00Z')
EXAMPLES['ProjectAuthorityDecision']=dict(version=1,digest='a'*64,approval_id=UID,reason='Works review signed')

# Exclude implementation-only structs and ensure no dangling references.
used=set()
def include(s):
 if isinstance(s,dict):
  if '$ref'in s:
   n=s['$ref'].split('/')[-1]
   if n not in used:
    used.add(n);include(S[n])
  for v in s.values():include(v)
 elif isinstance(s,list):
  for v in s:include(v)
O={'openapi':'3.1.0','info':{'title':'CosmicForge Business Operations â€” Sections 3â€“7','version':'1.4.0','description':'Canonical public prefix /api/v1/business. The explicit legacy /api/v1/business-operations alias has identical authentication and handlers; it is not a second API. All traffic crosses the Gateway; direct service calls require its signed internal identity. Trusted tenant comes from live session and membership, never an X-Organisation-ID override. Provider-specific assertion paths return 503 when unavailable. No SSO provider or downstream money movement is claimed.'},'servers':[{'url':'{base_url}','variables':{'base_url':{'default':'http://localhost:8080'}}}],'security':[{'BusinessBearer':[]}],'paths':{},'components':{'securitySchemes':{'BusinessBearer':{'type':'http','scheme':'bearer','bearerFormat':'Ed25519 JWT'}},'schemas':{}}}
folders={n:{'name':n,'item':[]} for n in ('00 Auth & Security','01 Organisation & Staff','02 Roles, Permissions & Approvals','03 Portfolio & Property Hierarchy','04 Authority & Verification','05 Listings & Content','06 Inventory & Availability','07 Rate Plans, Restrictions & Promotions','08 Channel Manager','09 Revenue Management','10 Reservations','11 Front Desk','12 Folio, Cashier & Night Audit','13 Guest CRM & Marketing','14 Residential','15 Commercial','16 Land','17 Sales & Buyer Management','18 Development & Off-Plan','19 Short-Let','20 Housekeeping','21 Maintenance & Assets','22 Managers','23 Professional Services & Data Rooms','24 Support & Service Recovery','25 Reviews & Reputation','26 Analytics & AI','27 Risk, Privacy & Disputes','28 Financing & Insurance','29 Smart Access','30 Group / Corporate / Event Sales','31 Integrations & Offline Sync','_Internal','_Webhooks','_Admin')}
error_defs={'400':('VALIDATION_ERROR','Invalid request fields.'),'401':('AUTHENTICATION_REQUIRED','Authentication required.'),'403':('PERMISSION_DENIED','Capability or scope denied.'),'404':('RESOURCE_NOT_FOUND','Resource not found.'),'409':('VERSION_CONFLICT','Version changed or idempotency conflicts.'),'429':('RATE_LIMITED','Try again later.'),'503':('SERVICE_UNAVAILABLE','Required provider is unavailable.')}
for r in R:
 method,path=r['method'],r['path'];name=method+' '+path
 collection=next((part for part in reversed(path.split('/')) if part in node_kinds or part=='phases'),None)
 if collection=='phases':collection='development-phases'
 graph_kind=node_kinds[collection][0] if collection else None
 response=r['response'];schema=ref(response) if not response.startswith('List:') else obj({'items':arr(ref(response[5:])),'limit':{'type':'integer'},'offset':{'type':'integer'},'next_offset':{'type':'integer'}},('items',))
 if path.endswith('/auth/mfa/verify'):schema={'oneOf':[ref('Tokens'),obj({'verified':{'type':'boolean'}},('verified',),True)]}
 wrapped=obj({'data':schema},('data',))
 parameters=[]
 for param in re.findall(r'\{([^}]+)\}',path):parameters.append({'name':param,'in':'path','required':True,'schema':typ('ids.ID')})
 if response.startswith('List:') and response!='List:MFAMethod':
  parameters +=[{'name':'limit','in':'query','schema':{'type':'integer','minimum':1,'maximum':100,'default':50}},{'name':'offset','in':'query','schema':{'type':'integer','minimum':0,'maximum':100000,'default':0}}]
 if path in ('/api/v1/business/branches','/api/v1/business/regions','/api/v1/business/departments','/api/v1/business/teams','/api/v1/business/staff') and method=='GET':parameters.append({'name':'status','in':'query','schema':{'type':'string'}})
 if path=='/api/v1/business/approvals' and method=='GET':parameters.append({'name':'state','in':'query','schema':{'type':'string','enum':['DRAFT','PENDING','APPROVED','REJECTED','EXPIRED','CANCELLED']}})
 if method=='GET' and path.removeprefix('/api/v1/business/').split('/')[0] in node_kinds and response=='List:Node':
  parameters += [{'name':'branch_id','in':'query','schema':typ('ids.ID')},{'name':'state','in':'query','schema':{'type':'string','enum':['DRAFT','ACTIVE','INACTIVE','RETIRED','ARCHIVED']}},{'name':'q','in':'query','schema':{'type':'string','maxLength':200}}]
 parameters.append({'name':'X-Request-ID','in':'header','required':False,'schema':{'type':'string','maxLength':128}})
 if method=='GET' and path.startswith('/api/v1/business/supply/') and path.rsplit('/',1)[1] in ('catalogue','orders','rentals','service-bookings','returns','warranties','rfqs'):
  parameters += [{'name':scope,'in':'query','schema':typ('ids.ID'),'description':'Optional restriction to this verified property ancestor.'} for scope in ('branch_id','department_id')]
  parameters += [{'name':'property_id','in':'query','required':True,'schema':typ('ids.ID')},{'name':'cursor','in':'query','schema':typ('ids.ID')}]
  if path.endswith('/catalogue'):parameters += [{'name':'kind','in':'query','required':True,'schema':{'type':'string','enum':['products','services','equipment','vendors','wholesale']}},{'name':'q','in':'query','schema':typ('string')},{'name':'region','in':'query','schema':typ('string')}]
 if path in ('/internal/v1/business-supply/provider-assignments/{id}/payment','/internal/v1/business-supply/provider-assignments/{id}/asset-service'):
  parameters.append({'name':'account_id','in':'query','required':True,'schema':typ('ids.ID')})
 if method=='GET' and path.endswith('/project-authorizations/{id}/handover/defects'):
  parameters.append({'name':'before','in':'query','schema':typ('ids.ID')})
 if path=='/internal/v1/business-supply/project-authorizations/{id}/schedule':
  parameters.append({'name':'digest','in':'query','required':True,'schema':{'type':'string','pattern':'^[0-9a-f]{64}$'}})
 for key,kind,required in commercial_queries(r.get('handler',''))+operational_queries(r.get('handler','')):
  querySchema={'type':'integer','minimum':0} if kind=='integer' else typ('ids.ID') if kind=='uuid' else {'type':'string','format':'date'} if kind=='date' else {'type':'string'}
  parameters.append({'name':key,'in':'query','required':required,'schema':querySchema})
 if r['idempotent']:parameters.append({'name':'Idempotency-Key','in':'header','required':True,'schema':{'type':'string','minLength':8,'maxLength':128}})
 desc='Authentication: '+('public account entry through authenticated Gateway' if r['public'] else 'business access JWT plus live account/session')+'. '
 desc+='Permission: '+(r['capability'] or 'own account / current membership')+'. Scope: trusted organisation and resolved resource hierarchy. '
 if r['step_up']:desc+='Recent MFA (under five minutes) required where configured; see operation-specific rules. '
 desc+=('Idempotency-Key is required; replay returns the original committed result, changed payload conflicts. ' if r['idempotent'] else 'Optimistic version, token single-use or documented provider key protects applicable retries. ')+r['notes']
 response_example=example(schema)
 if graph_kind and response in ('Node','List:Node'):
  item=copy.deepcopy(S['Node']['example']);item.update({'kind':graph_kind,'non_sellable':graph_kind=='COMMON_AREA','code':graph_kind+'-001','name':'Example '+graph_kind.replace('_',' ').title(),'attributes':{'classification':{'UNIT':'APARTMENT','COMMON_AREA':'NON_SELLABLE','ASSET':'AIR_CONDITIONER','PROPERTY':'MIXED_USE'}.get(graph_kind,graph_kind)}})
  if graph_kind not in ('PORTFOLIO','DEVELOPMENT','PARCEL','PROPERTY'):item['parents']=[{'edge_id':UID,'parent_id':UID,'relation':'CONTAINS'}]
  if graph_kind=='ROOM':item['room_type_id']=UID
  response_example=item if response=='Node' else {'items':[item],'limit':50,'offset':0}
 responses={str(r['status']):{'description':'Committed success','content':{'application/json':{'schema':wrapped,'example':{'data':response_example}}}}}
 for success_status in r.get('success_statuses',[]):responses[str(success_status)]=copy.deepcopy(responses[str(r['status'])]);responses[str(success_status)]['description']='Committed new version'
 for code,override in r.get('success_example_overrides',{}).items():responses[str(code)]['content']['application/json']['example']['data'].update(override)
 for code,description in r.get('success_description_overrides',{}).items():responses[str(code)]['description']=description
 for code,(err,msg) in error_defs.items():responses[code]={'description':msg,'content':{'application/json':{'schema':ref('Error'),'example':{'error':{'code':err,'message':msg,'request_id':'example-request'}}}}}
 operation_id=re.sub('[^a-zA-Z0-9]+','_',name).strip('_')
 if operation_id in USED_OPERATION_IDS:operation_id=re.sub('[^a-zA-Z0-9]+','_',r['method']+' '+r['path'].replace('-','_dash_')).strip('_')
 USED_OPERATION_IDS.add(operation_id)
 op={'operationId':operation_id,'summary':name,'description':desc,'x-permission':r['capability'] or 'self','x-step-up':r['step_up'],'x-idempotency-key':r['idempotent'],'parameters':parameters,'responses':responses}
 if r['public']:op['security']=[]
 if r.get('transport')=='internal':
  O['components']['securitySchemes']['ServiceBearer']={'type':'http','scheme':'bearer','bearerFormat':'Short-lived signed service JWT'}
  op['security']=[{'ServiceBearer':[]}];op['description']='Private service network only. '+r['capability']+'. Signed organisation delegation must match the owning connection. '+r['notes']
 if r.get('transport')=='partner':
  O['components']['securitySchemes']['PartnerKey']={'type':'apiKey','in':'header','name':'X-CF-Partner-Key','description':'Partner API key issued through the partner secret manager. Business stores only its SHA-256 fingerprint on an api_credentials record under an ACTIVE integration client.'}
  op['security']=[{'PartnerKey':[]}];op['x-permission']=r['capability'] or 'partner credential';op['description']='Partner API (Annex D.36). Authentication: X-CF-Partner-Key; never a business account session. Permission: integration client scope '+(r['capability'] or 'none')+'. '+r['notes']
  if r['path'].endswith('/reservations'):parameters.extend([{'name':'property_id','in':'query','required':False,'schema':typ('ids.ID')},{'name':'updated_since','in':'query','required':False,'schema':{'type':'string','format':'date-time'}},{'name':'limit','in':'query','required':False,'schema':{'type':'integer','minimum':1,'maximum':200}}])
  responses['429']={'description':'Client rate limit reached; Retry-After gives seconds to the next window.','content':{'application/json':{'schema':ref('Error'),'example':{'error':{'code':'RATE_LIMITED','message':'Rate limit exceeded.','request_id':'example-request'}}}}}
 if r.get('transport')=='webhook':
  O['components']['securitySchemes']['SupplyCallbackSignature']={'type':'apiKey','in':'header','name':'X-CF-Signature','description':'v1=HMAC-SHA256(timestamp + newline + canonical request path + newline + raw body), per-connection 32-byte key.'}
  op['security']=[{'SupplyCallbackSignature':[]}];op['description']='Provider callback via the configured Gateway. Per-connection signature and timestamp, certified capability and durable event/object-version dedupe required. '+r['notes'];parameters.extend([{'name':'X-CF-Timestamp','in':'header','required':True,'schema':{'type':'string','description':'Unix seconds; at most five minutes old or one minute ahead.'}}])

 body=None
 if r['request']:
  body=copy.deepcopy(EXAMPLES.get(r['request'],example(ref(r['request']))));
  if r['request']=='InventoryCreate' and graph_kind:
   body={'code':graph_kind+'-001','name':'Example '+graph_kind.replace('_',' ').title(),'attributes':{'classification':{'UNIT':'APARTMENT','COMMON_AREA':'NON_SELLABLE','PROPERTY':'MIXED_USE','ASSET':'AIR_CONDITIONER'}.get(graph_kind,graph_kind)}}
   if graph_kind in ('PORTFOLIO','DEVELOPMENT','PARCEL','PROPERTY'):body['branch_id']=UID
   else:body['parent_id']=UID
   if graph_kind=='ROOM':body['room_type_id']=UID
   if graph_kind=='FLOOR':body['attributes']={'floor_number':1}
   if graph_kind=='PARCEL':body['attributes'].update({'area_square_metres':'1250.25','geometry':{'type':'Polygon','coordinates':[[[3,6],[4,6],[4,7],[3,7],[3,6]]]}})
  if method=='POST' and path.endswith('/departments'):body['branch_id']=UID
  if method=='POST' and path.endswith('/teams'):body['department_id']=UID
  if method=='PATCH' and r['request']=='hierarchyCommand':body['version']=1
  if r.get('handler') in ('templatePatch','listingPatch'):body['version']=1
  if r.get('handler')=='complianceHoldRevoke':body['approval_id']=UID
  if r.get('handler')=='restrictionPatch':body.update({'state':'REVOKED','approval_id':UID})
  if r.get('handler')=='channelPatch':body['state']='SUSPENDED'
  if r.get('handler') in ('promotionPatch','addOnPatch','packagePatch'):body['approval_id']=UID
  op['requestBody']={'required':True,'content':{'application/json':{'schema':ref(r['request']),'example':body}}}
 O['paths'].setdefault(path,{})[method.lower()]=op;include(op)
 rawurl='{{base_url}}'+re.sub(r'\{([^}]+)\}',lambda m:'{{business_'+m[1]+'}}',path)
 headers=[{'key':'X-Request-ID','value':'{{$guid}}'},{'key':'Content-Type','value':'application/json'}]
 if r['idempotent']:headers.append({'key':'Idempotency-Key','value':'{{business_idempotency_key}}','description':'Set a new stable value per intended command; reuse only for exact retries.'})
 request={'method':method,'header':headers,'url':{'raw':rawurl,'host':['{{base_url}}'],'path':rawurl.split('}}',1)[1].strip('/').split('/')},'description':desc,'auth':({'type':'noauth'} if r['public'] else {'type':'bearer','bearer':[{'key':'token','value':'{{business_access_token}}','type':'string'}]})}
 if r.get('transport')=='internal':
  rawurl=rawurl.replace('{{base_url}}','{{business_internal_url}}');request['url']['raw']=rawurl;request['url']['host']=['{{business_internal_url}}'];request['auth']={'type':'bearer','bearer':[{'key':'token','value':'{{business_service_token}}','type':'string'}]}
 if r.get('transport')=='partner':
  request['auth']={'type':'noauth'};headers.append({'key':'X-CF-Partner-Key','value':'{{business_partner_key}}','description':'Partner API key from the partner secret manager; never a business access token.'})
 if r.get('transport')=='webhook':
  request['auth']={'type':'noauth'};headers.extend([{'key':'X-CF-Timestamp','value':'{{business_callback_timestamp}}'},{'key':'X-CF-Signature','value':'{{business_callback_signature}}'}])
 query=[]
 for parameter in parameters:
  if parameter['in']=='query':
   key=parameter['name'];value=('2027-01-02' if key=='date_from' else '2027-01-04' if key=='date_to' else 'NGN' if key=='currency' else '{{business_'+key+'}}')
   query.append({'key':key,'value':value,'disabled':not parameter.get('required',False)})
 if query:
  request['url']['query']=query;request['url']['raw']+=('?' if any(not q['disabled'] for q in query) else '')+ '&'.join(q['key']+'='+q['value'] for q in query if not q['disabled'])
 if body is not None:
  body=copy.deepcopy(body)
  for k in list(body):
   if k in ('password','current_password','new_password','invitation_token','refresh_token','mfa_token','key_base64') or (k=='code' and r['request'] in ('Code','MFAVerify')):body[k]='{{business_'+k+'}}'
  if 'email' in body:body['email']='{{business_payer_email}}' if r['request']=='ReservationCollectionCommand' else '{{business_email}}'
  def interpolate(value):
   if isinstance(value,dict):
    for k,v in value.items():
     if k.endswith('_id') and isinstance(v,str) and v==UID:
      variable={'scope_id':('business_organisation_id' if value.get('scope_kind')=='COMPANY' else 'business_branch_id'),'previous_verification_id':'business_verification_id','successor_membership_id':'business_successor_membership_id'}.get(k,'business_'+k)
      if k=='policy_id' and r['request'] in ('ReservationOverbookingQuote','ReservationOverbookingCommand'):variable='business_overbooking_policy_id'
      value[k]='{{'+variable+'}}'
     else:interpolate(v)
   elif isinstance(value,list):
    for child in value:interpolate(child)
  interpolate(body)
  if r.get('handler','').startswith('pmsAccess') and 'version' in body:body['version']='{{business_access_reference_version}}'
  if r['request']=='PMSAccessAcknowledgement':
   body['request_digest']='{{business_access_request_digest}}'
   body['credential_reference']='{{business_access_credential_reference}}'
  if r['request']=='PMSAccessConfigurationCommand':
   body['expected_version']='{{business_access_configuration_version}}'
   body['expires_at']='{{business_access_configuration_expires_at}}'
  if r['request']=='PMSRoomReconcileCommand':
   body['expected_room_version']='{{business_room_status_version}}'
   body['source_digest']='{{business_room_source_digest}}'
  if r['request']=='InventoryCreate' and graph_kind and 'parent_id' in body:body['parent_id']='{{business_'+{'DEVELOPMENT_PHASE':'development','BLOCK':'building','FLOOR':'block','UNIT':'floor','ROOM':'floor','ASSET':'room'}.get(graph_kind,'property')+'_id}}'
  rendered=json.dumps(body,indent=2)
  for numeric_variable in ('business_room_status_version','business_access_reference_version','business_access_configuration_version'):rendered=rendered.replace('"{{'+numeric_variable+'}}"','{{'+numeric_variable+'}}')
  request['body']={'mode':'raw','raw':rendered,'options':{'raw':{'language':'json'}}}
 success_statuses=sorted(set([r['status']]+r.get('success_statuses',[])))
 tests=[f'pm.test("Documented status", () => pm.expect([{",".join(map(str,success_statuses))},400,401,403,404,409,429,503]).to.include(pm.response.code));','const body = pm.response.json();','pm.test("Consistent envelope", () => pm.expect(body).to.have.property(pm.response.code < 300 ? "data" : "error"));', 'if (pm.response.code < 300) { const d = body.data; const tokens = d.tokens || d; if (tokens.access_token) pm.environment.set("business_access_token", tokens.access_token); if (tokens.refresh_token) pm.environment.set("business_refresh_token", tokens.refresh_token); for (const k of ["account_id","organisation_id","session_id","device_id","method_id","role_id","staff_id","invitation_id","capacity_id","capability_pack_id","delegation_id","break_glass_id","mfa_token","verification_id","handover_id","import_id","mapping_id","media_link_id","space_graph_id"]) if (d[k]) pm.environment.set("business_"+k,d[k]); if (d.handover_id) pm.environment.set("business_handover_id",d.handover_id); if (d.id) pm.environment.set("business_id",d.id); if (d.approval) pm.environment.set("business_approval_id",d.approval.approval_id || d.approval.id); if (d.policy) pm.environment.set("business_policy_id",d.policy.policy_id || d.policy.id); if (d.version) pm.environment.set("business_version",d.version); }']
 target=''
 for family,variable in [('roles','role_id'),('approval-policies','policy_id'),('approvals','approval_id'),('branches','branch_id'),('departments','department_id'),('teams','team_id'),('regions','region_id'),('devices','device_id'),('delegations','delegation_id'),('break-glass','break_glass_id'),('organisation/capacities','capacity_id'),('organisation/capability-packs','capability_pack_id')]:
  if path.startswith('/api/v1/business/'+family+'/'):target='business_'+variable
 if graph_kind and '{id}' in path:
  target='business_'+('property_id' if '/properties/{id}/' in path else 'development_id' if '/developments/{id}/' in path else graph_kind.lower()+'_id')
 if '/inventory-nodes/{id}' in path:target='business_node_id'
 if '/revenue/demand-snapshots/{id}' in path:target='business_snapshot_id'
 if '/groups/{id}' in path:target='business_group_id'
 if '/master-folios/{id}' in path:target='business_master_folio_id'
 if '/stays/{id}' in path:target='business_stay_id'
 if '/folios/{id}' in path:target='business_folio_id'
 if '/hospitality-arrival-automation/{id}' in path:target='business_arrival_policy_id'
 if '/hospitality-day-automation/{id}' in path:target='business_day_automation_policy_id'
 if '/folio-close-reviews/{id}' in path:target='business_folio_close_review_id'
 if '/access-grants/{id}' in path:target='business_access_reference_id'
 if '/room-assignments/{id}' in path:target='business_assignment_id'
 if '/cashier-shifts/{id}' in path:target='business_cashier_shift_id'
 if '/guest-requests/{id}' in path:target='business_guest_request_id'
 if '/guests/{id}' in path:target='business_guest_id'
 if '/corporate-customers/{id}' in path:target='business_corporate_id'
 if '/revenue/forecasts/{id}' in path:target='business_forecast_id'
 if '/revenue/policies/{id}' in path:target='business_rms_policy_id'
 if '/revenue/recommendations/{id}' in path:target='business_recommendation_id'
 if '/imports/{id}' in path:target='business_import_id'
 if '/migrations/{id}' in path:target='business_migration_id'
 if '/reservations/{id}' in path:target='business_reservation_id'
 if '/waitlist/{id}' in path:target='business_waitlist_id'
 if '/handover/{id}' in path:target='business_handover_id'
 prerequest=['if (!pm.environment.get("business_idempotency_key")) pm.environment.set("business_idempotency_key", pm.variables.replaceIn("{{$guid}}"));']
 if target:prerequest.append(f'if (pm.environment.get("{target}")) pm.variables.set("business_id",pm.environment.get("{target}"));')
 resource={**{('/'+k):v[0].lower()+'_id' for k,v in node_kinds.items()},'/regions':'region_id','/branches':'branch_id','/departments':'department_id','/teams':'team_id'}.get(path.removeprefix('/api/v1/business'))
 if graph_kind and r['request']=='InventoryCreate':resource=graph_kind.lower()+'_id'
 commercial_capture={'PMSArrivalPolicy':'arrival_policy_id','PMSDayAutomationPolicy':'day_automation_policy_id','PMSFolioCloseReview':'folio_close_review_id','PMSGroup':'group_id','PMSMasterFolioCreated':'master_folio_id','PMSEventBookingCreated':'event_booking_id','PMSAssignment':'assignment_id','PMSDrawerCreated':'drawer_id','PMSCashierShift':'cashier_shift_id','PMSAuditResult':'night_audit_id','PMSGuestRequest':'guest_request_id','PMSOfflineResult':'offline_receipt_id','Pool':'pool_id','Product':'product_id','CommercialChannelConnection':'connection_id','CommercialBulkView':'bulk_preview_id','CommercialListing':'listing_id','ReservationPolicyView':'reservation_policy_id','ReservationOverbookingPolicy':'overbooking_policy_id','RMSDemandSnapshot':'demand_snapshot_id','RMSForecastRun':'forecast_id','RMSPolicy':'rms_policy_id','RMSRecommendation':'recommendation_id','RMSSimulationRecord':'simulation_id','ReservationWaitlist':'waitlist_id','ReservationWaitlistOffer':'waitlist_offer_id','Promotion':'promotion_id','AddOn':'add_on_id','Package':'package_id'}
 if response in commercial_capture:tests.append(f'if(pm.response.code<300) pm.environment.set("business_{commercial_capture[response]}",body.data.id);')
 if r.get('handler')=='pmsAccessConfiguration':prerequest.append('if(!pm.environment.get("business_access_configuration_version"))pm.environment.set("business_access_configuration_version",0);if(!pm.environment.get("business_access_configuration_expires_at")||Date.parse(pm.environment.get("business_access_configuration_expires_at"))<=Date.now())pm.environment.set("business_access_configuration_expires_at",new Date(Date.now()+2*60*60*1000).toISOString());')
 if response=='AccessConfiguration':tests.append('if(pm.response.code===201){pm.environment.set("business_access_configuration_id",body.data.id);pm.environment.set("business_access_configuration_version",body.data.version);pm.environment.set("business_room_id",body.data.room_id);}')
 if response=='PMSAccessView':tests.append('if(pm.response.code<300){pm.environment.set("business_access_reference_id",body.data.reference.id);pm.environment.set("business_access_reference_version",body.data.reference.version);if(body.data.command)pm.environment.set("business_access_request_digest",body.data.command.request_digest);if(body.data.reference.provider_reference)pm.environment.set("business_access_credential_reference",body.data.reference.provider_reference);pm.test("Unknown device outcomes remain explicit",()=>{pm.expect(["UNKNOWN","RECORDED_ACTIVE","REVOCATION_REQUIRED","REVOKED"]).to.include(body.data.effective_state);if(body.data.reference.state==="UNKNOWN")pm.expect(body.data.delivery_confirmed).to.eql(false);});}')
 if response=='PMSArrivalPolicy':tests.append('if(pm.response.code===201){pm.environment.set("business_arrival_policy_version",body.data.version);pm.test("Bounded exposure only",()=>{pm.expect(body.data.max_total_minor).to.be.at.least(body.data.max_reservation_minor);pm.expect(["MANUAL","AUTOMATIC_NO_SHOW"]).to.include(body.data.mode);});}')
 if response=='PMSDayAutomationPolicy':tests.append('if(pm.response.code===201){pm.environment.set("business_day_automation_policy_version",body.data.version);pm.test("Bounded recorded policy",()=>{pm.expect(["MANUAL","AUDIT_ONLY","CLOSE_IF_CLEAR"]).to.include(body.data.mode);pm.expect(body.data.max_days_per_run).to.be.within(1,7);});}')
 if response=='PMSDayAutomationRevoked':tests.append('if(pm.response.code===201)pm.test("Latest policy revoked without fallback",()=>pm.expect(body.data.state).to.eql("REVOKED"));')
 if response=='PMSGroupCheckInsResult':tests.append('if(pm.response.code===201){pm.test("Atomic group arrival",()=>pm.expect(body.data.atomic).to.eql(true));pm.environment.set("business_group_stays",JSON.stringify(body.data.items));}')
 if response=='PMSGroupCheckOutsResult':tests.append('if(pm.response.code===200)pm.test("Atomic group departure",()=>pm.expect(body.data.atomic).to.eql(true));')
 if response=='PMSFiscalReviewResult':tests.append('if(pm.response.code<300){pm.environment.set("business_fiscal_review_id",body.data.review.id);pm.environment.set("business_fiscal_review_version",body.data.review.review_version);pm.environment.set("business_folio_item_id",body.data.review.folio_item_id);pm.environment.set("business_folio_version",body.data.folio_version);pm.test("Fiscal detail never duplicates a charge",()=>pm.expect(body.data.financial_effect).to.eql("DETAIL_ONLY"));}')
 if response=='PMSFolioClosed':tests.append('if(pm.response.code===200){pm.test("Closed only against exact current backing",()=>{pm.expect(body.data.folio.state).to.eql("CLOSED");pm.expect(body.data.balance_minor).to.eql(0);});pm.environment.set("business_reservation_version",body.data.reservation_version);}')
 if response=='PMSCheckInResult':tests.append('if(pm.response.code===201){pm.environment.set("business_stay_id",body.data.stay_id);pm.environment.set("business_folio_id",body.data.folio_id);pm.environment.set("business_reservation_version",body.data.reservation_version);pm.test("No fabricated device success",()=>pm.expect(body.data.access_state).to.eql("UNKNOWN"));}')
 if response=='PMSRoomSafetyRead':tests.append('if(pm.response.code===200){pm.environment.set("business_room_id",body.data.proof.room_id);pm.environment.set("business_room_status_version",body.data.proof.room_version);pm.environment.set("business_room_source_digest",body.data.source_digest);pm.test("Exact owning source digest",()=>pm.expect(body.data.source_digest).to.match(/^[a-f0-9]{64}$/));}')
 if response=='PMSRoomReconcileResult':tests.append('if(pm.response.code===200){pm.environment.set("business_room_reconciliation_id",body.data.report.id);pm.environment.set("business_room_status_version",body.data.room_version);pm.test("Reconciliation reports safety explicitly",()=>{pm.expect(body.data.safety_hold).to.be.a("boolean");pm.expect(body.data.report.proof).to.be.an("object");if(body.data.report.state==="OPERATOR_OBSERVATION")pm.expect(body.data.room_state).to.eql("VACANT_DIRTY");});}')
 if response=='PMSRoomStatus':tests.append('if(pm.response.code<300)pm.environment.set("business_room_status_version",body.data.version);')
 if response=='PMSAuditResult':tests.append('if(pm.response.code===201){pm.environment.set("business_business_day_id",body.data.snapshot.day.id);pm.environment.set("business_business_day_version",body.data.snapshot.day.version);pm.environment.set("business_night_audit_digest",body.data.snapshot_digest);}')
 if response in ('PMSFolioView','PMSFolioPostingResult','PMSFolioReconciled','PMSFolioClosed'):tests.append('if(pm.response.code<300){pm.environment.set("business_folio_id",body.data.folio.id);pm.environment.set("business_folio_version",body.data.folio.version);}')
 if response=='PMSOfflineResult':tests.append('if(pm.response.code===202)pm.test("Offline rejection remains reconciliation",()=>pm.expect(body.data.state).to.eql("RECONCILIATION_REQUIRED"));')
 if response=='CRMGuestRegistered':tests.append('if(pm.response.code<300){pm.environment.set("business_guest_id",body.data.guest.id);pm.environment.set("business_guest_version",body.data.guest.version);pm.environment.set("business_guest_source_reference",body.data.source_reference);}')
 if response=='CRMCorporateCustomer':tests.append('if(pm.response.code<300)pm.environment.set("business_corporate_id",body.data.id);')
 if response=='CRMCorporateContract':tests.append('if(pm.response.code<300){pm.environment.set("business_corporate_contract_id",body.data.id);pm.environment.set("business_corporate_contract_key",body.data.contract_key);pm.environment.set("business_corporate_contract_version",body.data.version);}')
 if response=='RMSRecommendation':tests.append('if(pm.response.code<300){pm.environment.set("business_change_digest",body.data.change_digest);pm.environment.set("business_recommendation_version",body.data.version);}')
 if response=='RMSPolicy':tests.append('if(pm.response.code<300)pm.environment.set("business_rms_policy_version",body.data.version);')
 if response=='RMSDemandSnapshot':tests.append('if(pm.response.code<300){pm.environment.set("business_snapshot_id",body.data.id);pm.environment.set("business_source_digest",body.data.source_digest);}')
 if response=='ReservationOverbookingPolicy':tests.append('if(pm.response.code<300)pm.environment.set("business_overbooking_policy_version",body.data.version);')
 if response=='CommercialMappingPreviewResult':tests.append('if(pm.response.code<300){pm.environment.set("business_mapping_preview_id",body.data.preview_id);pm.environment.set("business_mapping_digest",body.data.digest);}')
 if response=='CommercialBulkView':tests.append('if(pm.response.code<300){pm.environment.set("business_bulk_snapshot_digest",body.data.snapshot.digest);pm.environment.set("business_bulk_version",body.data.version);}')
 if response=='CommercialRateResult':tests.append('if(pm.response.code<300){pm.environment.set("business_rate_plan_id",body.data.rate_plan.id);if(body.data.rate_version)pm.environment.set("business_rate_version_id",body.data.rate_version.id);}')
 if response=='CommercialListingDetail':tests.append('if(pm.response.code<300){pm.environment.set("business_listing_id",body.data.listing.id);pm.environment.set("business_listing_version_id",body.data.current_version.id);}')
 if response=='ReservationDetail':tests.append('if(pm.response.code<300){pm.environment.set("business_reservation_id",body.data.reservation.id);pm.environment.set("business_reservation_version",body.data.reservation.version);if(body.data.rooms.length)pm.environment.set("business_reservation_room_id",body.data.rooms[0].id);const activeGroup=body.data.financial_groups.find(g=>g.allocation_relationship==="ACTIVE_ALLOCATION");if(activeGroup)pm.environment.set("business_financial_group_id",activeGroup.id);}')
 if response=='QuoteSnapshot':tests.append('if(pm.response.code<300){pm.environment.set("business_quote_id",body.data.quote_id);pm.test("Quote is not a reservation",()=>pm.expect(body.data.is_reservation).to.eql(false));}')
 if response=='CommercialReceiptResult':tests.append('if(pm.response.code<300) pm.test("No fabricated reservation acceptance",()=>pm.expect(body.data.canonical_reservation_accepted).to.eql(false));')
 if response=='Node':tests.append('if(pm.response.code<300){pm.environment.set("business_node_id",body.data.id);pm.environment.set("business_tree_version",body.data.tree_version);}')
 if resource and method=='POST':tests.append(f'if (pm.response.code===201) {{ pm.test("Created identifier",()=>pm.expect(body.data.id).to.match(/^[0-9a-f-]{{36}}$/)); pm.environment.set("business_{resource}",body.data.id); }}')
 if path.endswith('/auth/register'):tests.append('if (pm.response.code===201) pm.test("Draft organisation only",()=>{ pm.expect(body.data.organisation_state).to.eql("DRAFT"); pm.expect(body.data.account_id).to.be.a("string"); pm.expect(body.data.organisation_id).to.be.a("string"); });')
 if response=='ApprovalResult':tests.append('if (pm.response.code<300) pm.test("Approval identity and state",()=>{pm.expect(body.data.approval.id).to.be.a("string");pm.expect(["DRAFT","PENDING","APPROVED","REJECTED","CANCELLED","EXPIRED"]).to.include(body.data.approval.state);pm.environment.set("business_approval_version",body.data.version);});')
 if response=='Role':tests.append('if (pm.response.code<300 && body.data.role_id) pm.test("Role version",()=>pm.expect(body.data.version).to.be.above(0));')
 if path.endswith('/auth/login'):tests.append('if (pm.response.code===200) pm.test("MFA or access credentials",()=>{if(body.data.mfa_required) pm.expect(body.data.mfa_token).to.be.a("string");else pm.expect(body.data.tokens.access_token).to.be.a("string");});')
 if path.endswith('/staff') and method=='POST':tests.append('if(pm.response.code===201) pm.test("Invitation reference",()=>pm.expect(body.data.invitation_id).to.be.a("string"));')
 examples=[]
 for code,res in responses.items():examples.append({'name':res['description'],'originalRequest':copy.deepcopy(request),'status':res['description'],'code':int(code),'header':[{'key':'Content-Type','value':'application/json'}],'body':json.dumps(res['content']['application/json']['example'],indent=2)})
 folder='00 Auth & Security' if any(path.startswith('/api/v1/business/'+p) for p in ('auth','account','sessions','devices','memberships')) else ('02 Roles, Permissions & Approvals' if any('/'+p in path for p in ('roles','permissions','approval','delegations','break-glass','audit-events')) else '01 Organisation & Staff')
 if any(path.startswith('/api/v1/business/'+p) for p in tuple(node_kinds)+('inventory-nodes','imports','migrations')):folder='03 Portfolio & Property Hierarchy'
 if any(path.startswith('/api/v1/business/'+p) for p in ('listings','listing-templates')):folder='05 Listings & Content'
 if any(path.startswith('/api/v1/business/'+p) for p in ('inventory-pools','sellable-products','holds','allotments','calendar','availability','compliance-holds')) or path=='/api/v1/business/inventory':folder='06 Inventory & Availability'
 if any(path.startswith('/api/v1/business/'+p) for p in ('rate-plans','rate-plan-versions','rate-quotes','rates/','restrictions','promotions','packages','add-ons','tax-profiles','currency-policy')):folder='07 Rate Plans, Restrictions & Promotions'
 if path.startswith(('/api/v1/business/channels','/api/v1/business/channel-conflicts')):folder='08 Channel Manager'
 if path.startswith('/api/v1/business/revenue'):folder='09 Revenue Management'
 if path.startswith(('/api/v1/business/reservations','/api/v1/business/reservation-','/api/v1/business/waitlist')):folder='10 Reservations'
 if path.startswith(('/api/v1/business/guests','/api/v1/business/corporate-customers')):folder='13 Guest CRM & Marketing'
 if path.startswith(('/api/v1/business/front-desk','/api/v1/business/room-status','/api/v1/business/room-assignments','/api/v1/business/stays','/api/v1/business/groups','/api/v1/business/events','/api/v1/business/folios','/api/v1/business/folio-close-reviews','/api/v1/business/master-folios','/api/v1/business/cash-','/api/v1/business/cashier-','/api/v1/business/night-audit','/api/v1/business/business-day-','/api/v1/business/hospitality-policies','/api/v1/business/hospitality-exceptions')):folder='11 Front Desk'
 if path.startswith(('/api/v1/business/folios','/api/v1/business/folio-close-reviews','/api/v1/business/master-folios','/api/v1/business/cash-','/api/v1/business/cashier-','/api/v1/business/night-audit','/api/v1/business/business-day-','/api/v1/business/hospitality-policies','/api/v1/business/hospitality-exceptions')):folder='12 Folio, Cashier & Night Audit'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/authority',))):folder='04 Authority & Verification'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/inbox','/communication-contexts','/messaging-connections','/support-cases','/service-recovery'))):folder='24 Support & Service Recovery'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/reviews','/review-responses','/review-disputes','/reputation','/quality-issues','/quality-tasks'))):folder='25 Reviews & Reputation'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/leads','/lead-sources','/lead-assignments','/segments','/campaigns','/brand','/storefront','/upsell-','/attribution','/conversion'))):folder='13 Guest CRM & Marketing'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/ai/','/action-cards','/automation-rules','/dashboards','/reports','/benchmarks','/revenue/dashboard'))):folder='26 Analytics & AI'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/cost-centres','/fiscal-periods','/budgets','/expense-requests','/financial-obligations','/payout-','/revenue-splits','/channel-settlements','/financial-exceptions','/finance/','/tax-policy'))):folder='12 Folio, Cashier & Night Audit'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/rental-applications','/tenancies'))):folder='14 Residential'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/commercial/',))):folder='15 Commercial'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/land/',))):folder='16 Land'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/sales','/data-rooms'))):folder='17 Sales & Buyer Management'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/projects',))):folder='18 Development & Off-Plan'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/housekeeping',))):folder='20 Housekeeping'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/maintenance','/work-orders','/preventive-maintenance','/provider-assignments','/supply'))):folder='21 Maintenance & Assets'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/manager-assignments',))):folder='22 Managers'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/professional-appointments','/project-authorizations'))):folder='23 Professional Services & Data Rooms'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/risk-cases','/disputes','/privacy-requests'))):folder='27 Risk, Privacy & Disputes'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/financing','/insurance/'))):folder='28 Financing & Insurance'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/access/',))):folder='29 Smart Access'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/corporate-rates',))):folder='30 Group / Corporate / Event Sales'
 if path.startswith(tuple('/api/v1/business'+p for p in ('/integrations','/offline-sync','/reconciliation-tasks'))):folder='31 Integrations & Offline Sync'
 if path.startswith('/internal/'):folder='_Internal'
 if path.startswith('/webhooks/'):folder='_Webhooks'
 folders[folder]['item'].append({'name':name,'request':request,'response':examples,'event':[{'listen':'prerequest','script':{'type':'text/javascript','exec':prerequest}},{'listen':'test','script':{'type':'text/javascript','exec':tests}}]})
O['components']['schemas']={k:S[k] for k in sorted(used)}
collection_path=ROOT/'postman/CosmicForge_RealEstate.postman_collection.json'
collection=json.loads(collection_path.read_text(encoding='utf-8-sig'))
folder=next(x for x in collection['item'] if x['name']=='03 Business Operations');folder['description']=O['info']['description'];folder['item']=list(folders.values())
folders['_Internal']['description']='Signed service-only supply receipts and authoritative financial inputs. Service audience, caller allowlist and organisation delegation required; never routed by the public Gateway.'
folders['_Webhooks']['description']='Gateway-authenticated Marketplace business-supply.v1 HMAC callbacks. Exact raw body/path/timestamp signature and configured connection required. Booking.com and Airbnb callback signature contracts remain unavailable.'
folders['_Admin']['description']='No frontend administration bypass. Provider certification and least-privilege provisioning remain authorised operator actions.'
existing={v['key'] for v in collection.setdefault('variable',[])}
for key,value in {'business_access_token':'','business_refresh_token':'','business_email':'','business_password':'','business_current_password':'','business_new_password':'','business_mfa_token':'','business_code':'','business_invitation_token':'','business_idempotency_key':'','business_id':'','business_session_id':'','business_organisation_id':'','business_role_id':'','business_approval_id':'','business_policy_id':'','business_version':'','business_internal_url':'http://localhost:8080','business_service_token':'','business_key_base64':'','business_callback_timestamp':'','business_callback_signature':'','business_partner_key':'','business_digest':''}.items():
 if key not in existing:collection['variable'].append({'key':key,'value':value,'type':'string'})
outputs={ROOT/'contracts/public/openapi/business-operations.yaml':json.dumps(O,indent=2)+'\n',collection_path:json.dumps(collection,indent=2,ensure_ascii=False)+'\n',SERVICE/'contracts/routes.json':json.dumps(R,indent=2)+'\n'}
changed=[]
for p,text in outputs.items():
 if not p.exists() or p.read_text(encoding='utf-8-sig')!=text:
  changed.append(str(p.relative_to(ROOT)))
  if '--check' not in sys.argv:write_contract(p,text)
if '--check'in sys.argv and changed:raise SystemExit('Contract drift: '+', '.join(changed))
if '--validate' in sys.argv:
 from jsonschema import Draft202012Validator,RefResolver
 resolver=RefResolver.from_schema(O)
 for path,methods in O['paths'].items():
  for method,op in methods.items():
   if 'requestBody' in op:
    media=op['requestBody']['content']['application/json'];Draft202012Validator(media['schema'],resolver=resolver).validate(media['example'])
   for status,response in op['responses'].items():
    media=response['content']['application/json'];Draft202012Validator(media['schema'],resolver=resolver).validate(media['example'])
print(f'{len(R)} routes; {len(used)} typed schemas; '+('verified' if '--check'in sys.argv else 'generated'))
