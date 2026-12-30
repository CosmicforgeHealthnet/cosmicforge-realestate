import { useRef, useState } from "react";
import { articles } from "./helpArticles";

export function HelpCentre({
  lessons,
  disabled,
  select,
}: {
  lessons: { key: string; title: string; body: string; current: boolean }[];
  disabled: boolean;
  select: (index: number) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [search, query] = useState("");
  const [filter, change] = useState("All topics");
  const words = search.toLowerCase().trim().split(/\s+/);
  const topics = [
    ...articles,
    ...lessons.map((l) => ({
      lesson: l.key,
      title: l.title,
      body: l.body,
      recent: false,
      terms: "",
    })),
  ].flatMap((a) => {
    const index = lessons.findIndex((l) => l.key === a.lesson);
    if (
      index < 0 ||
      (filter === "What's new" && !a.recent) ||
      (filter === "This page" && !lessons[index].current)
    )
      return [];
    const text = [a.title, a.terms, a.body, lessons[index].title]
      .join(" ")
      .toLowerCase();
    return words.every((w) => text.includes(w)) ? [{ ...a, index }] : [];
  });
  function reset() {
    query("");
    change("All topics");
  }
  return (
    <>
      <button
        className="secondary"
        disabled={disabled}
        onClick={(event) => {
          // WebKit can leave the previous input focused after a pointer click.
          event.currentTarget.focus({ preventScroll: true });
          dialog.current?.showModal();
        }}
      >
        Help centre
      </button>
      <dialog
        className="helpCentre"
        aria-labelledby="help-title"
        ref={dialog}
        onClose={reset}
        onKeyDown={(e) => e.stopPropagation()}
      >
        <div className="helpHead">
          <div className="actions">
            <h2 id="help-title">Help centre</h2>
            <button
              className="secondary"
              onClick={() => dialog.current?.close()}
            >
              Close
            </button>
          </div>
          <label>
            Search help
            <input
              type="search"
              value={search}
              maxLength={100}
              onChange={(e) => query(e.target.value)}
              placeholder="Try offline or visits"
            />
          </label>
          <div className="actions">
            {["All topics", "This page", "What's new"].map((f) => (
              <button
                key={f}
                aria-pressed={filter === f}
                className={filter === f ? "primary" : "secondary"}
                onClick={() => change(f)}
              >
                {f}
              </button>
            ))}
          </div>
          <small role="status">
            {topics.length === 1 ? "1 topic" : topics.length + " topics"}
          </small>
        </div>
        {!topics.length && (
          <p>
            No matching help for this workspace.{" "}
            <button onClick={reset}>Clear filters</button>
          </p>
        )}
        {topics.map((a) => (
          <details key={a.title} className="helpTopic">
            <summary>{a.title}</summary>
            <p>{a.body}</p>
            <button
              className="secondary"
              disabled={disabled}
              onClick={() => {
                dialog.current?.close();
                select(a.index);
              }}
            >
              Open guide · {lessons[a.index].title}
            </button>
          </details>
        ))}
      </dialog>
    </>
  );
}
