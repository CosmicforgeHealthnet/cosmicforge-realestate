import { useState } from "react";
import { Panel, Rows, Row, Action, type Context } from "./desk";
import { call, label, money } from "./api";
import type { Result } from "./models";
type Args = { ctx: Context };
export function Area({
  ctx,
  a,
}: Args & { a: Result<"P250">["items"][number] }) {
  return (
    <article>
      <Row
        title={a.region_code}
        sub={a.city}
        state={a.active ? "ACTIVE" : "INACTIVE"}
      />
      <Action
        name={a.active ? "Pause service area" : "Resume service area"}
        confirm
        done={ctx.refresh}
        run={(_, key) =>
          call("P252", {
            key,
            path: { area_id: a.id },
            body: { version: a.version, active: !a.active },
          })
        }
      />
    </article>
  );
}
export function Capacity({
  ctx,
  c,
}: Args & { c: Result<"P042">["items"][number] }) {
  return (
    <article>
      <Row
        title={label(c.service_code) + " · " + c.region_code}
        sub={c.units_in_use + " of " + c.max_units + " units in use"}
        state={c.active ? "ACTIVE" : "PAUSED"}
      />
      <details>
        <summary>Adjust capacity</summary>
        <Action
          name="Update capacity"
          confirm
          done={ctx.refresh}
          run={(v, key) =>
            call("P044", {
              key,
              path: { rule_id: c.id },
              body: {
                version: c.version,
                max_units: Number(v.units),
                active: !!v.active,
              },
            })
          }
        >
          <label>
            Maximum units
            <input
              name="units"
              type="number"
              min={Math.max(1, c.units_in_use)}
              required
              defaultValue={c.max_units}
            />
          </label>
          <label>
            <input name="active" type="checkbox" defaultChecked={c.active} />
            Accept new work
          </label>
        </Action>
      </details>
    </article>
  );
}
export function PackageHistory({ ctx, id }: Args & { id: string }) {
  const path = { package_id: id };
  const [open, show] = useState(false);
  return (
    <>
      <button aria-expanded={open} onClick={() => show(!open)}>
        Terms and revisions
      </button>
      {open && (
        <Panel ctx={ctx} op="P157" title="Package versions" args={{ path }}>
          {(pkg) => {
            const v = pkg.current_version;
            if (!v || pkg.id !== id) return <p>No current terms.</p>;
            const draft = v.state === "DRAFT";
            return (
              <>
                <Rows items={pkg.versions || [v]}>
                  {(r) => (
                    <article key={r.id}>
                      <Row
                        title={r.name + " · v" + r.number}
                        state={r.state}
                        sub={r.terms}
                      />
                      <p>{r.description}</p>
                    </article>
                  )}
                </Rows>
                {pkg.state !== "RETIRED" && (
                  <Action
                    name={
                      draft ? "Save revised draft" : "Start new package version"
                    }
                    confirm
                    done={ctx.refresh}
                    run={(f, key) => {
                      const split = (s: string) =>
                        s
                          .split("\n")
                          .map((v) => v.trim())
                          .filter(Boolean);
                      const body = {
                        name: f.name,
                        description: f.description,
                        terms: f.terms,
                        inclusions: split(f.includes),
                        exclusions: split(f.excludes),
                      };
                      return draft
                        ? call("P158", { path, key, body })
                        : call("P161", { path, key, body });
                    }}
                  >
                    <label>
                      Service name
                      <input
                        defaultValue={v.name}
                        required
                        minLength={3}
                        name="name"
                      />
                    </label>
                    <label>
                      Description
                      <textarea
                        defaultValue={v.description}
                        name="description"
                      />
                    </label>
                    <label>
                      Included, one per line
                      <textarea
                        defaultValue={v.inclusions?.join("\n")}
                        name="includes"
                      />
                    </label>
                    <label>
                      Excluded, one per line
                      <textarea
                        defaultValue={v.exclusions?.join("\n")}
                        name="excludes"
                      />
                    </label>
                    <label>
                      Terms
                      <textarea defaultValue={v.terms} name="terms" required />
                    </label>
                  </Action>
                )}
              </>
            );
          }}
        </Panel>
      )}
    </>
  );
}
export function PublicProfile({ ctx, id }: Args & { id: string }) {
  const [open, show] = useState(false),
    [search, set] = useState<{ region_code?: string; cursor?: string }>();
  const path = { profile_id: id };
  return (
    <>
      <button aria-expanded={open} onClick={() => show(!open)}>
        View public profile
      </button>
      {open && (
        <>
          <Panel op="P065" args={{ path }} title="Public profile" ctx={ctx}>
            {(p) =>
              p.profile_id === id && (
                <>
                  <h3>{p.display_name}</h3>
                  <p>{p.bio}</p>
                  <p>
                    {p.languages?.join(" · ")} · {p.years_experience} years of
                    experience
                  </p>
                  {p.badges?.map((b) => (
                    <em key={b.kind}>{label(b.kind)}</em>
                  ))}
                  <Panel
                    op="P066"
                    args={{ path }}
                    title="Public availability"
                    ctx={ctx}
                  >
                    {(d) => (
                      <Rows items={d.items}>
                        {(r) => (
                          <Row
                            key={
                              r.region_code +
                              r.property_category +
                              r.service_code
                            }
                            title={
                              label(r.service_code) + " · " + r.region_code
                            }
                            sub={
                              r.units_available +
                              " units · " +
                              label(r.property_category)
                            }
                          />
                        )}
                      </Rows>
                    )}
                  </Panel>
                  <Panel
                    op="P067"
                    args={{ path }}
                    title="Public packages"
                    ctx={ctx}
                  >
                    {(d) => (
                      <Rows items={d.items}>
                        {(r) => (
                          <article key={r.package_id}>
                            <Row title={r.name} sub={r.description} />
                            <p>{r.terms}</p>
                            {r.price_books?.map((b) => (
                              <Row
                                key={b.price_book_id}
                                title={
                                  b.region_code +
                                  " · " +
                                  label(b.version.rule.model)
                                }
                                sub={
                                  b.version.from_price_minor == null
                                    ? "Calculated by quote"
                                    : "From " +
                                      money(
                                        b.version.from_price_minor,
                                        b.currency,
                                      )
                                }
                              />
                            ))}
                          </article>
                        )}
                      </Rows>
                    )}
                  </Panel>
                </>
              )
            }
          </Panel>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              set({
                region_code: String(new FormData(e.currentTarget).get("region"))
                  .trim()
                  .toUpperCase(),
              });
            }}
          >
            <label>
              Check directory visibility by region
              <input required name="region" placeholder="NG-LA" />
            </label>
            <button>Check visibility</button>
          </form>
          {search && (
            <Panel
              op="P064"
              ctx={ctx}
              args={{ query: { ...search, limit: 40 } }}
              title="Directory visibility"
            >
              {(d) =>
                d.items.some((r) => r.profile_id === id) ? (
                  <p role="status">
                    Your public profile appears in this region.
                  </p>
                ) : d.next_cursor ? (
                  <button
                    onClick={() => set({ ...search, cursor: d.next_cursor })}
                  >
                    Check next results
                  </button>
                ) : (
                  <p>Your listing was not found for this region.</p>
                )
              }
            </Panel>
          )}
        </>
      )}
    </>
  );
}
