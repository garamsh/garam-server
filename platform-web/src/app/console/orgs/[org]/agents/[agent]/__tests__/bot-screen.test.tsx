import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http, passthrough } from "msw";
import type { AddressInfo } from "node:net";
import { WebSocket as NodeSocket, WebSocketServer } from "ws";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { BotScreen } from "@/app/console/orgs/[org]/agents/[agent]/_components/bot-screen";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const PORTS = `${API_URL}/v1/orgs/acme/bots/rev/workspaces/main/ports`;

/** What the test VNC server saw of its clients. */
type Seen = { connections: number; pointer: number; closed: number };

/**
 * A VNC server that speaks RFB 3.8 over a WebSocket, as websockify
 * does: no security, a 16 by 16 screen, and one raw rectangle for the
 * first update the client asks.
 */
async function vncServer(reject: boolean) {
  const seen: Seen = { connections: 0, pointer: 0, closed: 0 };
  const wss = new WebSocketServer({
    port: 0,
    host: "127.0.0.1",
    verifyClient: () => !reject,
    handleProtocols: (protocols) => [...protocols][0] ?? false,
  });
  wss.on("connection", (socket) => {
    seen.connections += 1;
    socket.on("close", () => {
      seen.closed += 1;
    });
    let step = 0;
    socket.send(Buffer.from("RFB 003.008\n"));
    socket.on("message", (data: Buffer) => {
      if (step === 0) {
        socket.send(Buffer.from([1, 1])); // one security type: none
        step = 1;
      } else if (step === 1) {
        socket.send(Buffer.from([0, 0, 0, 0])); // security result: ok
        step = 2;
      } else if (step === 2) {
        const init = Buffer.alloc(24 + 4);
        init.writeUInt16BE(16, 0);
        init.writeUInt16BE(16, 2);
        init.set([32, 24, 0, 1], 4); // 32 bpp, depth 24, little endian, true colour
        init.writeUInt16BE(255, 8);
        init.writeUInt16BE(255, 10);
        init.writeUInt16BE(255, 12);
        init.set([16, 8, 0], 14);
        init.writeUInt32BE(4, 20);
        init.write("test", 24);
        socket.send(init);
        step = 3;
      } else if (data[0] === 3) {
        const update = Buffer.alloc(16 + 16 * 16 * 4, 0xff);
        update.set([0, 0, 0, 1, 0, 0, 0, 0, 0, 16, 0, 16, 0, 0, 0, 0]);
        socket.send(update);
      } else if (data[0] === 5) {
        seen.pointer += 1;
      }
    });
  });
  await new Promise((done) => wss.once("listening", done));
  const { port } = wss.address() as AddressInfo;
  return { seen, port, close: () => wss.close() };
}

/** The canvas calls noVNC draws with, which jsdom has no canvas to take. */
function fakeCanvas() {
  const drawn = vi.fn();
  const context = {
    createImageData: (w: number, h: number) => ({
      data: new Uint8ClampedArray(w * h * 4),
      width: w,
      height: h,
    }),
    getImageData: (_x: number, _y: number, w: number, h: number) => ({
      data: new Uint8ClampedArray(w * h * 4),
      width: w,
      height: h,
    }),
    putImageData: drawn,
    drawImage: drawn,
    fillRect: drawn,
    save: () => {},
    restore: () => {},
    scale: () => {},
    translate: () => {},
    clearRect: () => {},
  };
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(
    context as unknown as CanvasRenderingContext2D,
  );
  return drawn;
}

/** The routes of a workspace whose screen port is open, previewed at the VNC server. */
function routes(port: number, preview: "ok" | "refused") {
  const redeemed = vi.fn();
  server.use(
    http.get(PORTS, () =>
      HttpResponse.json({ ports: [{ port: 6080, url: "http://x/" }] }),
    ),
    http.post(`${PORTS}/6080/preview`, () =>
      preview === "ok"
        ? HttpResponse.json({
            url: `http://127.0.0.1:${port}/.garam-preview-session?code=one-time`,
          })
        : HttpResponse.json(
            { title: "Forbidden", status: 403, detail: "No." },
            { status: 403 },
          ),
    ),
    http.get(`http://127.0.0.1:${port}/websockify`, () => passthrough()),
    http.get(`http://127.0.0.1:${port}/.garam-preview-session`, () => {
      redeemed();
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return redeemed;
}

/**
 * Lets React run the work it has already scheduled. Such work reads
 * `window` even where it changes nothing, so a test waits for it before
 * it takes `window` away, and before the page is left: what comes after
 * the leaving is what the test is about.
 */
const reactIdle = () => new Promise((done) => setTimeout(done, 50));

let vnc: Awaited<ReturnType<typeof vncServer>>;

afterEach(() => {
  vnc?.close();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("bot screen", () => {
  beforeEach(() => {
    // The socket reaches the test server itself, not the test's mock.
    vi.stubGlobal("WebSocket", NodeSocket);
    vi.stubGlobal(
      "ImageData",
      class {
        constructor(
          public data: Uint8ClampedArray,
          public width: number,
          public height: number,
        ) {}
      },
    );
    document.elementFromPoint = () => null;
    vi.stubGlobal(
      "ResizeObserver",
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    );
  });

  it("draws the screen of the test VNC server, watching first, and lets the keyboard and mouse in only on Operate", async () => {
    vnc = await vncServer(false);
    const drawn = fakeCanvas();
    const redeemed = routes(vnc.port, "ok");
    render(<BotScreen org="acme" bot="rev" workspaces={["main"]} />);

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "View screen" }));

    await screen.findByRole("button", { name: "Operate" });
    expect(redeemed).toHaveBeenCalledTimes(1);
    expect(vnc.seen.connections).toBe(1);
    await waitFor(() => expect(drawn).toHaveBeenCalled());

    const stage = screen.getByLabelText("The bot's screen");
    const canvas = stage.querySelector("canvas") as HTMLCanvasElement;
    await user.pointer({ target: canvas, keys: "[MouseLeft]" });
    expect(vnc.seen.pointer).toBe(0);

    await user.click(screen.getByRole("button", { name: "Operate" }));
    await screen.findByRole("button", { name: "Watch only" });
    await user.pointer({ target: canvas, keys: "[MouseLeft]" });
    await waitFor(() => expect(vnc.seen.pointer).toBeGreaterThan(0));
  });

  it("hears nothing more of the socket once the person has left", async () => {
    vnc = await vncServer(false);
    fakeCanvas();
    routes(vnc.port, "ok");
    const { unmount } = render(
      <BotScreen org="acme" bot="rev" workspaces={["main"]} />,
    );
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "View screen" }));
    await screen.findByRole("button", { name: "Operate" });

    await reactIdle();
    unmount();
    // A state set now is one set after the page is gone: React reads
    // `window` for it, and the run fails on the error.
    vi.stubGlobal("window", undefined);
    await vi.waitFor(() => expect(vnc.seen.closed).toBe(1));
    await new Promise((done) => setTimeout(done, 50));
  });

  it("sets nothing where the person left before garam answered", async () => {
    const asked = Promise.withResolvers<void>();
    const answer = Promise.withResolvers<void>();
    server.use(
      http.get(PORTS, async () => {
        asked.resolve();
        await answer.promise;
        return HttpResponse.json(
          { title: "Forbidden", status: 403, detail: "No." },
          { status: 403 },
        );
      }),
    );
    const { unmount } = render(
      <BotScreen org="acme" bot="rev" workspaces={["main"]} />,
    );
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "View screen" }));
    await asked.promise;

    await reactIdle();
    unmount();
    // As above: a state set now fails the run.
    vi.stubGlobal("window", undefined);
    answer.resolve();
    await new Promise((done) => setTimeout(done, 100));
  });

  it("says the connection is refused where the preview host refuses the socket", async () => {
    vnc = await vncServer(true);
    fakeCanvas();
    routes(vnc.port, "ok");
    render(<BotScreen org="acme" bot="rev" workspaces={["main"]} />);

    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "View screen" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The screen refused the connection.",
    );
    expect(vnc.seen.connections).toBe(0);
    expect(screen.queryByRole("button", { name: "Operate" })).toBeNull();
  });

  it("opens no connection where garam refuses the preview", async () => {
    vnc = await vncServer(false);
    fakeCanvas();
    const redeemed = routes(vnc.port, "refused");
    render(<BotScreen org="acme" bot="rev" workspaces={["main"]} />);

    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "View screen" }));

    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(redeemed).not.toHaveBeenCalled();
    expect(vnc.seen.connections).toBe(0);
  });

  it("opens the screen's port first where it is not open", async () => {
    vnc = await vncServer(false);
    fakeCanvas();
    routes(vnc.port, "ok");
    const opened = vi.fn();
    server.use(
      http.get(PORTS, () => HttpResponse.json({ ports: [] })),
      http.put(`${PORTS}/6080`, () => {
        opened();
        return HttpResponse.json({ port: 6080 });
      }),
    );
    render(<BotScreen org="acme" bot="rev" workspaces={["main"]} />);

    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "View screen" }));

    await screen.findByRole("button", { name: "Operate" });
    expect(opened).toHaveBeenCalledTimes(1);
  });
});
