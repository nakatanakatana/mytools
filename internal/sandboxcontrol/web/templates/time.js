(() => {
  const fullFormatter = new Intl.DateTimeFormat(undefined, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
    timeZoneName: "short",
  });
  const shortFormatter = new Intl.DateTimeFormat(undefined, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
    timeZoneName: "short",
  });

  function formatLocalDate(date, shortFmt) {
    const parts = (shortFmt ? shortFormatter : fullFormatter).formatToParts(date);
    const get = (type) => parts.find((p) => p.type === type)?.value ?? "";
    const y = get("year");
    const mo = get("month");
    const d = get("day");
    const h = get("hour");
    const mi = get("minute");
    const s = get("second");
    const tz = get("timeZoneName");
    const timePart = shortFmt ? `${h}:${mi}` : `${h}:${mi}:${s}`;
    return tz ? `${y}-${mo}-${d} ${timePart} ${tz}` : `${y}-${mo}-${d} ${timePart}`;
  }

  function formatLocalTimes(root) {
    const scope = root && root.querySelectorAll ? root : document;
    const nodes = scope.querySelectorAll("time[datetime]:not([data-tz-formatted])");
    for (const el of nodes) {
      const raw = (el.getAttribute("datetime") || "").trim();
      if (!raw) continue;
      const d = new Date(raw);
      if (Number.isNaN(d.getTime())) continue;
      if (!el.getAttribute("title")) {
        el.setAttribute("title", raw);
      }
      el.textContent = formatLocalDate(d, el.dataset.fmt === "short");
      el.dataset.tzFormatted = "1";
    }
  }

  window.formatLocalTimes = formatLocalTimes;
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", () => formatLocalTimes(document));
  } else {
    formatLocalTimes(document);
  }
  document.addEventListener("htmx:afterSwap", (ev) => {
    formatLocalTimes(ev.detail && ev.detail.target ? ev.detail.target : document);
  });
})();
