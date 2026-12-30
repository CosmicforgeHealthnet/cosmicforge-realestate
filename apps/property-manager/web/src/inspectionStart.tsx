import { useState } from "react";
import { MapPin } from "lucide-react";
import { call, message } from "./api";

type Fix = {
  latitude: number;
  longitude: number;
  at: number;
  accuracy: number;
};
export function InspectionStart({
  task,
  refresh,
}: {
  task: string;
  refresh: () => void;
}) {
  const [fix, save] = useState<Fix>();
  const [state, change] = useState<"locating" | "submitting" | "ready">(
    "ready",
  );
  const [status, tell] = useState("");
  const [key, setKey] = useState(() => crypto.randomUUID());
  function reset(value?: Fix) {
    save(value);
    setKey(crypto.randomUUID());
    tell("");
    change("ready");
  }
  function locate() {
    const failed = () => {
      reset();
      tell(
        "Location unavailable. Try again or open the inspection without sharing your location.",
      );
    };
    if (!navigator.geolocation) {
      failed();
      return;
    }
    change("locating");
    navigator.geolocation.getCurrentPosition(
      ({ coords, timestamp }) => {
        if (
          !Number.isFinite(coords.latitude) ||
          !Number.isFinite(coords.longitude)
        ) {
          failed();
          return;
        }
        reset({
          latitude: coords.latitude,
          longitude: coords.longitude,
          accuracy: coords.accuracy,
          at: timestamp,
        });
      },
      failed,
      { timeout: 12000, maximumAge: 0, enableHighAccuracy: false },
    );
  }
  async function start() {
    if (state !== "ready" || !navigator.onLine) return;
    if (fix && Date.now() - fix.at > 120000) {
      reset();
      tell("Location expired. Take a new reading or open without it.");
      return;
    }
    tell("");
    change("submitting");
    try {
      await call("P081", {
        key,
        path: { task_id: task },
        body: fix
          ? {
              location_consented: true,
              latitude: fix.latitude,
              longitude: fix.longitude,
            }
          : { location_consented: false },
      });
      refresh();
    } catch (e) {
      tell(message(e));
      change("ready");
    }
  }
  return (
    <div data-guide="inspection">
      <p>
        Location is optional. If you include it, your position is saved once
        with this inspection when you open it.
      </p>
      {fix && (
        <p role="status">
          Location ready · accuracy about {Math.ceil(fix.accuracy)} m
        </p>
      )}
      {status && <p role="alert">{status}</p>}
      <div className="actions">
        <button
          className="primary"
          type="button"
          disabled={state !== "ready" || !navigator.onLine}
          onClick={start}
        >
          {state === "submitting"
            ? "Opening…"
            : fix
              ? "Open inspection with location"
              : "Open inspection"}
        </button>
        <button
          type="button"
          className="secondary"
          disabled={state !== "ready"}
          onClick={fix ? () => reset() : locate}
        >
          <MapPin aria-hidden />
          {state === "locating"
            ? "Locating…"
            : fix
              ? "Remove location"
              : "Use my location once"}
        </button>
      </div>
    </div>
  );
}
