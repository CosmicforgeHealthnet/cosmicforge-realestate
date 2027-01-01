"""Run from the repository root. Reject unclassified or removed operations."""
import csv
import json
import re
from pathlib import Path

here = Path(__file__).parent
apps = here.parents[2] / "apps/property-manager"
web = [apps / "web/server.mjs", apps / "web/src/tour.ts", apps / "web/src/intent.ts", apps / "web/src/fieldStore.ts", *(apps / "web/src").glob("*.tsx")]
native = [f for f in (apps / "mobile/lib").rglob("*.dart") if f.name != "generated.dart"]


def references(files):
    return {match.upper() for f in files for match in re.findall(r"\b[pP]\d{3}\b", f.read_text(encoding="utf-8"))}


web_refs, native_refs = references(web), references(native)
signed = set("P255 P256 P276 P281 P035 P039 P043 P142 P156 P159 P172 P175 P229 P230 P231 P251 P263 P264 P265 P266 P269 P270 P271 P272 P273 P277 P278 P282 P285 P040 P041 P089 P090 P091 P092 P093 P094 P095 P096 P097 P098 P099 P102 P103 P104 P105 P106 P144 P257 P025 P026 P027 P028 P029 P030 P031 P169 P170 P062 P180 P249 P253 P054 P044 P064 P065 P066 P067 P157 P158 P161 P174 P177 P252 P288 P289".split())
owner_visit = set("P018 P032 P034 P035 P046 P047 P048 P049 P050 P051 P056 P057 P058 P059 P060 P068 P074 P075 P076 P081 P082 P083 P086 P087 P089 P114 P115 P117 P118 P120 P121 P122 P123 P126 P127 P142 P144 P146 P149 P150 P151 P152 P153 P166 P167 P235 P247 P269 P270 P288 P290".split())
business_visit = set("P018 P032 P034 P035 P056 P057 P058 P059 P060 P068 P074 P075 P076 P080 P081 P082 P083 P086 P087 P089 P114 P115 P126 P127 P129 P130 P131 P132 P134 P142 P144 P146 P147 P166 P167 P235 P239 P240 P241 P242 P243 P244 P245 P269 P270 P288".split())
rotation_visit = set("P032 P035 P038 P039 P056 P068 P089 P142 P144 P166 P269 P270 P288".split())
links_visit = set("P032 P034 P035 P054 P062 P068 P089 P142 P144 P166 P169 P180 P249 P253 P269 P270 P271 P272 P273 P274 P275 P276 P277 P278 P279 P280 P282 P283 P284 P285 P288".split())
account_visit = set("P001 P023 P024 P033 P034 P035 P036 P037 P040 P041 P054 P055 P062 P063 P068 P089 P142 P143 P144 P166 P169 P180 P181 P182 P249 P253 P254 P269 P270 P277 P285 P288".split())
restore_visit = set("P025 P027 P028 P029 P030 P031 P032 P034 P035 P056 P068 P089 P142 P144 P166 P269 P270 P288".split())
price_visit = set("P002 P003 P005 P006 P007 P008 P009 P010 P011 P013 P032 P034 P035 P042 P056 P068 P070 P071 P072 P089 P108 P142 P144 P155 P160 P162 P164 P166 P171 P173 P174 P175 P176 P177 P228 P250 P262 P269 P270 P288".split())
appeal_visit = set("P018 P034 P035 P042 P052 P053 P056 P058 P068 P089 P142 P144 P146 P155 P166 P171 P173 P228 P231 P233 P234 P235 P250 P262 P269 P270 P288".split())
purchase_visit = set("P018 P019 P020 P034 P035 P040 P041 P057 P060 P068 P074 P089 P135 P139 P142 P144 P148 P166 P167 P259 P269 P270 P288".split())
service_visit = set("P018 P019 P020 P034 P035 P040 P041 P057 P060 P068 P074 P089 P138 P139 P140 P141 P142 P144 P148 P166 P167 P259 P269 P270 P288".split())
hire_visit = set("P018 P019 P020 P034 P035 P040 P041 P056 P057 P060 P068 P074 P089 P136 P139 P142 P144 P148 P166 P167 P238 P258 P259 P261 P268 P269 P270 P288".split())
sale_visit = set("P018 P019 P020 P034 P035 P040 P041 P045 P056 P057 P059 P060 P068 P074 P089 P125 P142 P144 P166 P167 P247 P269 P270 P288".split())
survey_visit = set("P018 P019 P020 P034 P035 P056 P057 P059 P060 P068 P074 P089 P142 P144 P166 P167 P183 P219 P227 P269 P270 P288".split())
legal_visit = set("P018 P034 P035 P040 P041 P056 P057 P068 P074 P089 P142 P144 P166 P167 P184 P185 P186 P187 P188 P189 P190 P191 P192 P193 P194 P195 P196 P197 P198 P199 P200 P201 P202 P203 P204 P205 P206 P207 P208 P209 P210 P211 P212 P213 P214 P215 P216 P217 P218 P219 P220 P221 P222 P223 P224 P225 P226 P269 P270 P286 P287 P288".split())
hotel_visit = set("P018 P034 P035 P040 P041 P056 P057 P059 P060 P068 P074 P089 P107 P113 P142 P144 P145 P166 P167 P246 P269 P270 P288".split())
stay_visit = set("P034 P035 P056 P057 P059 P060 P068 P074 P089 P117 P118 P119 P142 P144 P166 P167 P239 P240 P241 P245 P246 P269 P270 P288".split())
repair_visit = set("P018 P022 P034 P035 P056 P057 P059 P060 P068 P074 P089 P127 P128 P142 P144 P166 P167 P232 P269 P270 P288".split())
lease_visit = set("P018 P019 P020 P034 P035 P040 P041 P056 P057 P059 P060 P061 P068 P074 P089 P142 P144 P166 P167 P237 P260 P269 P270 P288".split())
application_visit = set("P012 P018 P019 P020 P034 P035 P040 P041 P056 P057 P059 P060 P068 P074 P089 P142 P144 P166 P167 P267 P269 P270 P288".split())
listing_visit = set("P034 P035 P056 P057 P058 P059 P060 P068 P074 P089 P126 P142 P144 P166 P167 P269 P270 P288".split())
staff_visit = set("P018 P021 P032 P034 P035 P040 P041 P056 P057 P068 P074 P075 P076 P077 P078 P079 P081 P082 P083 P084 P085 P086 P087 P088 P089 P091 P093 P095 P098 P100 P101 P105 P114 P115 P116 P124 P142 P144 P147 P166 P167 P168 P219 P235 P236 P248 P269 P270 P288".split())
appointment_browser = set("P016 P017 P178 P179 P002 P003 P004 P006 P011 P013 P014 P015 P032 P034 P035 P056 P068 P089 P108 P142 P144 P166 P269 P270 P288".split())
finance_browser = set("P002 P013 P032 P034 P035 P056 P068 P069 P070 P072 P073 P089 P108 P109 P110 P111 P112 P142 P144 P162 P163 P164 P165 P166 P269 P270 P288".split())
android_device = set("P018 P032 P034 P035 P039 P042 P043 P046 P047 P048 P049 P050 P051 P054 P055 P056 P057 P058 P059 P062 P064 P065 P066 P067 P068 P069 P070 P074 P076 P081 P082 P083 P086 P087 P088 P089 P117 P118 P119 P120 P121 P122 P123 P126 P142 P143 P146 P147 P149 P150 P152 P153 P155 P156 P157 P158 P159 P162 P164 P167 P168 P169 P170 P171 P172 P173 P174 P175 P177 P180 P228 P229 P231 P235 P236 P249 P250 P251 P252 P253 P262 P263 P264 P265 P266 P269 P270 P271 P272 P273 P277 P285 P288 P289".split())
ios_device = set("P018 P032 P034 P035 P039 P042 P043 P046 P047 P048 P049 P050 P051 P054 P055 P056 P057 P058 P059 P062 P065 P066 P067 P068 P069 P070 P074 P076 P081 P082 P083 P086 P087 P088 P089 P117 P118 P119 P120 P121 P122 P123 P126 P142 P143 P146 P147 P149 P150 P152 P153 P155 P156 P157 P159 P162 P164 P167 P169 P171 P172 P173 P175 P180 P228 P229 P231 P235 P236 P249 P250 P251 P253 P262 P263 P264 P265 P266 P269 P270 P271 P272 P273 P277 P285 P288".split())
android_signed = set("P035 P039 P056 P142 P269 P270 P166".split())
fixture = set("P247 P290 P045 P183 P127 P128 P267 P002 P003 P004 P006 P011 P032 P034 P035 P056 P057 P058 P059 P060 P070 P072 P073 P162 P164 P165 P074 P076 P081 P082 P083 P086 P089 P142 P144 P167 P269 P270 P286 P287 P219 P220 P221 P203 P204 P208 P196 P197 P198 P199 P200 P239 P240 P241 P242 P244 P245 P018 P019 P020 P260 P149 P150 P151 P120 P123 P046 P048 P114 P116 P147 P259 P166 P246 P288 P289".split())
records = list(csv.DictReader((here / "routes.csv").open()))
for audience, spec in [("P", "public/openapi/property-manager"), ("I", "internal/openapi/property-manager-service-domain")]:
    paths = json.loads(Path("contracts/" + spec + ".yaml").read_text(encoding="utf-8"))["paths"]
    index = {(path, m.upper()): op for path, methods in paths.items() for m, op in methods.items()}
    for row in records:
        ref, method, route, op_id, area, consumer = list(row.values())[:6]
        if ref[0] != audience:
            continue
        op = index.pop((route, method))
        assert op["operationId"] == op_id
        internal = audience == "I"
        params = op.get("parameters", [])
        status = next(s for s in op["responses"] if s.startswith("2"))
        ptr = spec + ".yaml#/paths/" + route.replace("/", "~1") + "/" + method.lower()
        state = "excluded: signed service" if internal else "open"
        row.update(service="property-manager-service",
                   authentication="service JWT" if internal else "PM bearer" if op["security"] else "public/challenge",
                   permission=op.get("description", "public"), workflow=op["summary"],
                   request=ptr + "/requestBody" if "requestBody" in op else "no body",
                   parameters=" ".join(p["name"] + ("*" if p["required"] else "") for p in params),
                   response=ptr + "/responses/" + status,
                   errors=" ".join(k for k in op["responses"] if not k.startswith("2")) or "undocumented",
                   keyed=any(p["name"] == "Idempotency-Key" for p in params),
                   web="referenced" if ref in web_refs else state,
                   android="referenced" if ref in native_refs else state,
                   ios="referenced" if ref in native_refs else state,
                   automated="signed service browser" if ref in service_visit else "signed purchase browser" if ref in purchase_visit else "signed mandate decline and second-session denial" if ref in {"P133","P154"} else "signed multi-replica restoration" if ref in rotation_visit else "signed linking browser" if ref in links_visit else "signed account security browser" if ref in account_visit else "signed recovery browser" if ref in restore_visit else "signed price amendment browser" if ref in price_visit else "signed appeal browser" if ref in appeal_visit else "signed reservation release" if ref=="P137" else "signed equipment browser" if ref in hire_visit else "signed sale browser" if ref in sale_visit else "signed survey browser" if ref in survey_visit else "signed legal browser" if ref in legal_visit else "signed hotel browser" if ref in hotel_visit else "signed stay browser" if ref in stay_visit else "signed repair browser" if ref in repair_visit else "signed lease browser" if ref in lease_visit else "signed application browser" if ref in application_visit else "signed listing browser" if ref in listing_visit else "signed staff supervision browser" if ref in staff_visit else "signed appointment browser" if ref in appointment_browser else "signed fee and handover browser" if ref in finance_browser else "signed browser publication, links, company or recovery" if ref in signed else "signed inspection browser journey" if ref in owner_visit | business_visit else "browser fixture" if ref in fixture else "unverified",
                   e2e=" | ".join(e for ok,e in [(ref in service_visit,"web: TestPropertyManagerServiceBrowserRealProcess"),(ref in purchase_visit,"web: TestPropertyManagerPurchaseBrowserRealProcess"),(ref in {"P133","P154"},"web: TestPropertyManagerDeclineBrowserRealProcess"),(ref in rotation_visit,"web: TestPropertyManagerRotationBrowserRealProcess"),(ref in links_visit,"web: TestPropertyManagerLinksBrowserRealProcess"),(ref in account_visit,"web: TestPropertyManagerAccountBrowserRealProcess"),(ref in restore_visit,"web: TestPropertyManagerRecoveryBrowserRealProcess"),(ref in price_visit,"web: TestPropertyManagerPriceBrowserRealProcess"),(ref in appeal_visit,"web: TestPropertyManagerAppealBrowserRealProcess"),(ref in hire_visit or ref=="P137","web: TestPropertyManagerReleaseBrowserRealProcess"),(ref in hire_visit,"web: TestPropertyManagerHireBrowserRealProcess"),(ref in sale_visit,"web: TestPropertyManagerSaleBrowserRealProcess"),(ref in survey_visit,"web: TestPropertyManagerSurveyBrowserRealProcess"),(ref in legal_visit,"web: TestPropertyManagerProfessionalBrowserRealProcess"),(ref in hotel_visit,"web: TestPropertyManagerHotelBrowserRealProcess"),(ref in stay_visit,"web: TestPropertyManagerStayBrowserRealProcess"),(ref in repair_visit,"web: TestPropertyManagerArtisanBrowserRealProcess"),(ref in lease_visit,"web: TestPropertyManagerTenancyBrowserRealProcess"),(ref in ios_device,"ios: TestPropertyManagerNativeJourney, 53127328085"),(ref in application_visit,"web: TestPropertyManagerViewingBrowserRealProcess"),(ref in listing_visit,"web: TestPropertyManagerListingBrowserRealProcess"),(ref in staff_visit,"web: TestPropertyManagerStaffBrowserRealProcess"),(ref in appointment_browser,"web: TestPropertyManagerAppointmentBrowserRealProcess"),(ref in finance_browser,"web: TestPropertyManagerFinanceBrowserRealProcess"),(ref in signed,"web: TestPropertyManagerBrowserRealProcess"),(ref in owner_visit,"web: TestPropertyManagerOwnerBrowserRealProcess"),(ref in business_visit,"web: TestPropertyManagerBusinessBrowserRealProcess"),(ref in android_signed,"android: TestPropertyManagerAndroidRealProcess"),(ref in android_device,"android: TestPropertyManagerNativeJourney")] if ok) or "unverified",
                   dependency="service caller" if internal else "PM_VISITOR_KEYS on API and worker for code-bearing visits, plus device proof" if ref in ("P059","P060") else "handler contract, UI and gateway proof")
    assert not index, list(index)

for name, selected in {"API_COVERAGE_MATRIX": records,
                       "BACKEND_ONLY": [r for r in records if r["consumer"] == "server only"],
                       "SHARED_INFRASTRUCTURE": [r for r in records if r["consumer"] == "lifecycle"]}.items():
    with (here / (name + ".csv")).open("w", newline="", encoding="utf-8") as f:
        writer = csv.DictWriter(f, fieldnames=records[0].keys(), lineterminator="\n")
        writer.writeheader()
        writer.writerows(selected)

for platform in ("web", "android", "ios"):
    with (here / (platform.upper()+"_COVERAGE.csv")).open("w", newline="", encoding="utf-8") as f:
        writer = csv.DictWriter(f, fieldnames=["ref", "method", "route", "consumer", platform, "e2e", "dependency"], extrasaction="ignore", lineterminator="\n")
        writer.writeheader()
        writer.writerows(dict(r, e2e=" | ".join(v for v in r["e2e"].split(" | ") if v.startswith(platform+":")) or "unverified") for r in records if r["ref"].startswith("P"))
    print(platform, sum(r[platform] == "referenced" for r in records), "references, not verified coverage")
