import { pageBounds, parseCanvas, type CanvasElement } from "@/lib/canvas";
import type { translator } from "@/lib/messages";

function shape(e: CanvasElement) {
  const stroke = e.strokeColor;
  const common = {
    stroke,
    strokeWidth: e.strokeWidth,
    fill: e.backgroundColor,
    transform: e.angle
      ? `rotate(${(e.angle * 180) / Math.PI} ${e.x + e.width / 2} ${e.y + e.height / 2})`
      : undefined,
  };
  switch (e.type) {
    case "rectangle":
    case "frame":
    case "image":
      return (
        <rect
          x={e.x}
          y={e.y}
          width={e.width}
          height={e.height}
          rx={e.type === "rectangle" ? 4 : 0}
          {...common}
          fill={e.type === "image" ? "none" : common.fill}
        />
      );
    case "ellipse":
      return (
        <ellipse
          cx={e.x + e.width / 2}
          cy={e.y + e.height / 2}
          rx={e.width / 2}
          ry={e.height / 2}
          {...common}
        />
      );
    case "diamond":
      return (
        <polygon
          points={`${e.x + e.width / 2},${e.y} ${e.x + e.width},${e.y + e.height / 2} ${e.x + e.width / 2},${e.y + e.height} ${e.x},${e.y + e.height / 2}`}
          {...common}
        />
      );
    case "arrow":
    case "line":
    case "freedraw":
      return (
        <polyline
          points={e.points.map((p) => `${e.x + p[0]},${e.y + p[1]}`).join(" ")}
          {...common}
          fill="none"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      );
    case "text":
      return (
        <text
          x={e.x}
          y={e.y + e.fontSize}
          fontSize={e.fontSize}
          fill={e.strokeColor}
        >
          {e.text.split("\n").map((line, i) => (
            <tspan key={i} x={e.x} dy={i === 0 ? 0 : e.fontSize * 1.2}>
              {line}
            </tspan>
          ))}
        </text>
      );
    default:
      return null;
  }
}

/**
 * A canvas as the pages it holds, each drawn as an image of its
 * elements (ADR-0277). It is made of the numbers, colours and text the
 * platform read the canvas with: nothing in it runs.
 */
export function CanvasView({
  content,
  t,
}: {
  content: string;
  t: ReturnType<typeof translator>;
}) {
  const pages = parseCanvas(content);
  if (!pages) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t("documents.canvasUnreadable")}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted-foreground">
        {t("documents.canvasNote")}
      </p>
      <h2 className="text-sm font-medium">{t("documents.canvasPages")}</h2>
      {pages.map((page, i) => {
        const live = page.elements.filter((e) => !e.isDeleted);
        const box = pageBounds(page);
        return (
          <figure key={page.id} className="flex flex-col gap-2">
            <figcaption className="text-sm font-medium">
              {t("documents.canvasPage", {
                number: i + 1,
                name: page.name,
              })}
              <span className="ml-2 font-normal text-muted-foreground">
                {t("documents.canvasElements", { count: live.length })}
              </span>
            </figcaption>
            {live.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t("documents.canvasEmpty")}
              </p>
            ) : (
              <svg
                role="img"
                aria-label={t("documents.canvasPage", {
                  number: i + 1,
                  name: page.name,
                })}
                viewBox={`${box.x} ${box.y} ${box.width} ${box.height}`}
                className="max-h-[32rem] w-full rounded-lg border bg-background text-foreground"
              >
                {live.map((e) => (
                  <g key={e.id}>{shape(e)}</g>
                ))}
              </svg>
            )}
          </figure>
        );
      })}
    </div>
  );
}
