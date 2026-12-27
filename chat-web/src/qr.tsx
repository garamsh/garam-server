// The code a phone scans, drawn as shapes of the page: its text holds a
// secret that goes to no other place (spec 6.3).

import qrcode from "qrcode-generator";

export function Qr({ text, label }: { text: string; label: string }) {
  const code = qrcode(0, "M");
  code.addData(text);
  code.make();
  const size = code.getModuleCount();
  let dark = "";
  for (let row = 0; row < size; row++) {
    for (let column = 0; column < size; column++) {
      if (code.isDark(row, column)) dark += `M${column} ${row}h1v1h-1z`;
    }
  }
  // Black on white in either theme, as a camera reads it.
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox={`0 0 ${size} ${size}`}
      shapeRendering="crispEdges"
      className="mx-auto mt-5.5 mb-4 size-62 rounded-2xl border bg-white p-4.5 text-black"
    >
      <path fill="currentColor" d={dark} />
    </svg>
  );
}
