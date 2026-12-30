import express from "express";
import { z } from "zod";
import { randomBytes } from "node:crypto";
import { resolve } from "node:path";
import routes from "./routes.json" with { type: "json" };

const app = express(),
  dev = process.argv.includes("--dev"),
  port = Number(process.env.PORT || 4180);
const origin = new URL(process.env.PM_ORIGIN || "http://127.0.0.1:" + port);
const gateway = new URL(process.env.PM_GATEWAY || "http://127.0.0.1:8080");
for (const u of [origin, gateway]) {
  if (
    u.username ||
    u.password ||
    u.pathname !== "/" ||
    u.search ||
    u.hash ||
    (u.protocol !== "https:" &&
      !(
        u.protocol === "http:" &&
        ["localhost", "127.0.0.1"].includes(u.hostname)
      ))
  )
    throw Error("Configure a secure origin");
}
const secure = origin.protocol === "https:",
  cookie = secure ? "__Host-pm" : "pm_local";
const storage = process.env.PM_MEDIA_ORIGIN
  ? new URL(process.env.PM_MEDIA_ORIGIN)
  : null;
if (
  storage &&
  (storage.protocol !== "https:" ||
    storage.origin !== process.env.PM_MEDIA_ORIGIN)
)
  throw Error("Use a single HTTPS media origin");
const uploads = {
  mediaStart: {
    path: "/api/v1/media/uploads",
    method: "POST",
    auth: true,
    keyed: true,
    query: [],
  },
  mediaFinish: {
    path: "/api/v1/media/{id}/complete",
    method: "POST",
    auth: true,
    keyed: true,
    query: [],
  },
  mediaStatus: {
    path: "/api/v1/media/{id}",
    method: "GET",
    auth: true,
    keyed: false,
    query: [],
  },
};
const mediaInput = z.strictObject({
  filename: z.string().regex(/^evidence[.](pdf|jpg|png)$/),
  mime_type: z.enum(["application/pdf", "image/jpeg", "image/png"]),
  size_bytes: z
    .number()
    .int()
    .min(1)
    .max(15 * 1024 * 1024),
  checksum_sha256: z.string().regex(/^[a-f0-9]{64}$/),
  document_type: z.enum([
    "ID_DOCUMENT_FRONT",
    "ID_DOCUMENT_BACK",
    "PHOTO_WITH_DOCUMENT",
    "CAC_CERTIFICATE",
    "PROFESSIONAL_CERTIFICATE",
    "INSURANCE_POLICY",
    "WORK_EVIDENCE",
  ]),
});
const opts = { path: "/", secure, httpOnly: true, sameSite: "strict" };
const sessions = new Map();
const recoveries = new Map(),
  recoveryCookie = cookie + "-recovery";
setInterval(() => {
  for (const [k, s] of recoveries)
    if (s.until <= Date.now()) recoveries.delete(k);
  for (const [k, s] of sessions) if (s.until <= Date.now()) sessions.delete(k);
}, 60000).unref();
app.disable("x-powered-by");
app.use((req, res, next) => {
  res
    .set("Referrer-Policy", "no-referrer")
    .set("X-Content-Type-Options", "nosniff");
  if (!dev)
    res.set(
      "Content-Security-Policy",
      "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; object-src 'none'; style-src 'self' 'unsafe-inline'; form-action 'self'; connect-src 'self' " +
        (storage?.origin || (secure ? "" : "http://127.0.0.1:*")),
    );
  next();
});
app.post("/session/:ref", express.json({ limit: "2mb" }), async (req, res) => {
  res.set("Cache-Control", "private, no-store");
  const fail = (status, code) => res.status(status).json({ error: { code } });
  if (
    req.get("Origin") !== origin.origin ||
    req.get("X-Ownesto") !== "manager" ||
    !req.is("application/json")
  )
    return fail(403, "ORIGIN_DENIED");
  const ref = req.params.ref;
  if (
    (!Object.hasOwn(routes, ref) && !Object.hasOwn(uploads, ref)) ||
    ref === "P038"
  )
    return fail(404, "UNKNOWN_OPERATION");
  const op = routes[ref] ?? uploads[ref],
    { body, path = {}, query = {}, key } = req.body || {};
  let outgoing = body;
  const recoveryHandle = req.headers.cookie
    ?.split(/;\s*/)
    .find((v) => v.startsWith(recoveryCookie + "="))
    ?.slice(recoveryCookie.length + 1);
  function clearRecovery() {
    recoveries.delete(recoveryHandle);
    res.clearCookie(recoveryCookie, opts);
  }
  if (["P026", "P027", "P028", "P029", "P030"].includes(ref)) {
    if (
      (ref === "P026" || ref === "P029") &&
      typeof body?.cancel_code === "string" &&
      body.cancel_code.trim()
    ) {
      outgoing = { cancel_code: body.cancel_code.trim() };
    } else {
      const recovery = recoveries.get(recoveryHandle);
      if (!recovery || recovery.until <= Date.now()) {
        clearRecovery();
        return fail(401, "INVALID_RECOVERY");
      }
      if (ref === "P027" && secure && !storage)
        return fail(503, "MEDIA_ORIGIN_REQUIRED");
      outgoing = { ...body, recovery_token: recovery.token };
      delete outgoing.cancel_code;
    }
  }
  if (ref === "mediaStart") {
    const parsed = mediaInput.safeParse(body);
    if (!parsed.success) return fail(400, "INVALID_DOCUMENT");
    if (secure && !storage) return fail(503, "MEDIA_ORIGIN_REQUIRED");
    const { document_type, ...file } = parsed.data;
    outgoing =
      document_type === "WORK_EVIDENCE"
        ? {
            ...file,
            media_class:
              file.mime_type === "application/pdf" ? "DOCUMENT" : "IMAGE",
            access_classification: "PRIVATE",
          }
        : {
            ...parsed.data,
            media_class: "VERIFICATION_DOCUMENT",
            access_classification: "DOMAIN_RESTRICTED",
          };
  }
  if (ref === "mediaFinish") outgoing = {};
  const handle = req.headers.cookie
    ?.split(/;\s*/)
    .find((v) => v.startsWith(cookie + "="))
    ?.slice(cookie.length + 1);
  const session = sessions.get(handle);
  function clear() {
    sessions.delete(handle);
    res.clearCookie(cookie, opts);
  }
  if (op.auth && (!session || session.until <= Date.now())) {
    clear();
    return fail(401, "SIGN_IN_REQUIRED");
  }
  if (
    op.keyed &&
    (typeof key !== "string" || !/^[a-zA-Z0-9_-]{8,128}$/.test(key))
  )
    return fail(400, "INTENT_REQUIRED");
  if (
    op.auth &&
    req.body?.actor !== undefined &&
    (!session.actor || session.actor !== req.body.actor)
  )
    return fail(401, "SESSION_CHANGED");
  const target = new URL(
    op.path.replace(/\{(\w+)\}/g, (_, name) => {
      const val = path?.[name];
      return typeof val === "string" &&
        (name === "mandate_source"
          ? /^(OWNER|BUSINESS)$/
          : /^[a-f0-9-]{36}$/i
        ).test(val)
        ? val
        : "!";
    }),
    gateway,
  );
  if (target.pathname.includes("!")) return fail(400, "INVALID_REFERENCE");
  for (const name of op.query)
    if (query?.[name] != null && query[name] !== "")
      target.searchParams.set(name, String(query[name]));
  const send = (url, method, data, token, id) =>
    fetch(url, {
      method,
      signal: AbortSignal.timeout(20000),
      redirect: "error",
      headers: {
        "Content-Type": "application/json",
        "X-Device-Platform": "WEB",
        ...(token ? { Authorization: "Bearer " + token } : {}),
        ...(id ? { "Idempotency-Key": id } : {}),
      },
      body: method === "GET" ? undefined : JSON.stringify(data),
    });
  const update = (s, t) => {
    if (
      typeof t?.access_token !== "string" ||
      typeof t.refresh_token !== "string" ||
      !(Date.parse(t.refresh_token_expires_at) > Date.now()) ||
      !Number.isFinite(Date.parse(t.access_token_expires_at))
    )
      throw Error();
    Object.assign(s, {
      access: t.access_token,
      refresh: t.refresh_token,
      until: Date.parse(t.refresh_token_expires_at),
      expires: Date.parse(t.access_token_expires_at),
    });
  };
  async function refresh() {
    if (!session.rotating)
      session.rotating = (async () => {
        const r = await send(new URL(routes.P038.path, gateway), "POST", {
          refresh_token: session.refresh,
        });
        if (r.status === 401 || r.status === 403) {
          clear();
          return false;
        }
        if (!r.ok) throw Error();
        update(session, (await r.json()).data);
        return sessions.get(handle) === session;
      })().finally(() => {
        delete session.rotating;
      });
    return session.rotating;
  }
  try {
    if (op.auth && session.expires < Date.now() + 15000 && !(await refresh()))
      return fail(401, "SIGN_IN_REQUIRED");
    const token = op.auth ? session.access : undefined;
    let r = await send(target, op.method, outgoing, token, key);
    if (
      r.status === 401 &&
      op.auth &&
      op.method === "GET" &&
      (session.access !== token || (await refresh()))
    )
      r = await send(target, "GET", undefined, session.access);
    if (
      ref === "P032" ||
      (op.auth && r.status === 401) ||
      (r.ok && ["P001", "P033"].includes(ref))
    )
      clear();
    if (r.ok && (ref === "P035" || (ref === "P026" && !outgoing.cancel_code)))
      clearRecovery();
    if (r.status === 204) return res.status(204).end();
    const payload = await r.json();
    if (!r.ok) {
      if (r.headers.has("retry-after"))
        res.set("Retry-After", r.headers.get("retry-after"));
      return fail(r.status, payload.error?.code || "REQUEST_FAILED");
    }
    if (ref === "P142") session.actor = payload.data.id;
    if (ref === "P031") {
      const { recovery_token, expires_at, evidence_required } = payload.data;
      const until = Date.parse(expires_at);
      if (!recovery_token || !(until > Date.now()))
        return fail(502, "INVALID_RECOVERY");
      const handle = randomBytes(32).toString("hex");
      recoveries.delete(recoveryHandle);
      recoveries.set(handle, { token: recovery_token, until });
      res.cookie(recoveryCookie, handle, {
        ...opts,
        maxAge: until - Date.now(),
      });
      return res.json({ data: { expires_at, evidence_required } });
    }
    if (["P027", "P182", "P243"].includes(ref)) {
      const ticket =
        ref === "P027" ? payload.data.upload : payload.data.download;
      const url = new URL(ticket.url);
      const valid = storage
        ? url.origin === storage.origin
        : !secure && url.protocol === "http:" && url.hostname === "127.0.0.1";
      if (
        !valid ||
        url.username ||
        url.password ||
        url.hash ||
        !(Date.parse(ticket.expires_at) > Date.now()) ||
        ticket.method !== (ref === "P027" ? "PUT" : "GET") ||
        (ref !== "P027" && ticket.media_id !== payload.data.media_id)
      )
        return fail(502, "INVALID_TRANSFER");
    }
    if (["P196", "P217", "P198", "P201"].includes(ref)) {
      const transfer = payload.data;
      const download = ref === "P196" || ref === "P217";
      const parts = ref === "P201" ? transfer : transfer.parts;
      const tickets = parts ? (parts.next ?? []) : [transfer];
      if (
        !Array.isArray(tickets) ||
        tickets.some((ticket) => {
          const url = new URL(ticket.url);
          const valid = storage
            ? url.origin === storage.origin
            : !secure &&
              url.protocol === "http:" &&
              url.hostname === "127.0.0.1";
          return (
            !valid ||
            url.username ||
            url.password ||
            url.hash ||
            ticket.method !== (download ? "GET" : "PUT")
          );
        })
      )
        return fail(502, "INVALID_TRANSFER");
      if (
        download &&
        (!transfer.sha256 ||
          !transfer.expires_at ||
          Date.parse(transfer.expires_at) <= Date.now())
      )
        return fail(502, "INVALID_TRANSFER");
    }
    if (ref === "mediaStart") {
      const { upload, media } = payload.data;
      const destination = new URL(upload.url);
      const approved = storage
        ? destination.origin === storage.origin
        : !secure &&
          destination.protocol === "http:" &&
          destination.hostname === "127.0.0.1";
      if (
        !approved ||
        upload.method !== "PUT" ||
        destination.username ||
        destination.password
      )
        return fail(502, "INVALID_UPLOAD");
      return res.status(r.status).json({
        data: {
          id: media.media_id,
          url: destination.href,
          headers: upload.headers || {},
        },
      });
    }
    if (ref === "mediaStatus" || ref === "mediaFinish") {
      const { media_id, status, scan_status } = payload.data;
      return res.json({ data: { media_id, status, scan_status } });
    }
    if (ref === "P035") {
      const state = {};
      update(state, payload.data);
      const id = randomBytes(32).toString("hex");
      sessions.delete(handle);
      sessions.set(id, state);
      res.cookie(cookie, id, { ...opts, maxAge: state.until - Date.now() });
      return res.json({ data: { authenticated: true } });
    }
    return res.status(r.status).json({ data: payload.data });
  } catch {
    if (ref === "P032") clear();
    return fail(502, "GATEWAY_UNAVAILABLE");
  }
});
app.use((err, req, res, next) =>
  res.status(400).json({ error: { code: "INVALID_REQUEST" } }),
);
if (dev) {
  const { createServer } = await import("vite");
  app.use(
    (await createServer({ server: { middlewareMode: true } })).middlewares,
  );
} else {
  app.use(express.static("dist"));
  app.get(["/", "/manager", "/manager/*path"], (_, res) =>
    res.sendFile(resolve("dist/index.html")),
  );
}
app.listen(port, process.env.PM_HOST || "127.0.0.1", () =>
  console.log("Property Manager listening on port", port),
);
