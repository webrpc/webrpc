import { afterEach, test, expect, vi } from "vitest";

import {
  WebrpcError,
  Chat,
  Fetch,
  SubscribeMessagesResponse,
  Message,
  WebrpcServerPanicError,
  WebrpcStreamLostError,
} from "../src/rpc.gen";

const data = [
  {
    id: 1,
    username: "John",
    text: "Hello",
    createdAt: new Date().toISOString(),
  },
  {
    id: 2,
    username: "Joe",
    text: "Hi",
    createdAt: new Date().toISOString(),
  },
  {
    id: 3,
    username: "John",
    text: "How are you?",
    createdAt: new Date().toISOString(),
  },
] satisfies Message[];

// createMockFetch returns a fetch that answers with an NDJSON stream of data,
// one {"message": ...} line per item, or with body and status when given.
function createMockFetch(
  {
    status,
    body,
    errorAfter,
    closeStream,
  }: {
    status?: number;
    body?: BodyInit;
    errorAfter?: number;
    closeStream?: boolean;
  } = {
    status: 200,
    body: undefined,
    errorAfter: undefined,
    closeStream: true,
  }
): Fetch {
  return function mockFetch() {
    const stream = new ReadableStream({
      start(controller) {
        data.forEach((item) => {
          const buffer = new TextEncoder().encode(
            JSON.stringify({ message: item }) + "\n"
          );
          controller.enqueue(buffer);
        });

        if (errorAfter) {
          setTimeout(() => {
            controller.error(new Error("connection reset"));
          }, errorAfter);
        } else if (closeStream) {
          controller.close();
        }
      },
    });

    return Promise.resolve(
      new Response(body ?? stream, {
        status,
        headers: {
          "Content-Type": "application/x-ndjson",
        },
      })
    );
  };
}

const req = { username: "John" };
const onMessage = () => {};
const onError = () => {};

afterEach(() => {
  vi.useRealTimers();
});

test("call onOpen right before opening stream", async () => {
  const api = new Chat("", createMockFetch());

  const onOpen = vi.fn();
  await api.subscribeMessages(req, { onOpen, onMessage, onError }).closed;

  expect(onOpen).toHaveBeenCalled();
});

test("call onMessage with correct data", async () => {
  const api = new Chat("", createMockFetch());

  const messages: Message[] = [];
  const onMessage = (msg: SubscribeMessagesResponse) => {
    messages.push(msg.message);
  };
  await api.subscribeMessages(req, { onMessage, onError }).closed;

  expect(messages).toEqual(data);
});

test("call onClose when stream is done", async () => {
  const api = new Chat("", createMockFetch());

  const onClose = vi.fn();
  await api.subscribeMessages(req, { onMessage, onError, onClose }).closed;

  expect(onClose).toHaveBeenCalled();
});

test("call onError with WebrpcServerPanicError on server panic", async () => {
  const api = new Chat(
    "",
    createMockFetch({ status: 500, body: JSON.stringify({ code: -6 }) })
  );

  let error: WebrpcError | undefined;
  const onError = (err: WebrpcError) => {
    error = err;
  };
  await api.subscribeMessages(req, { onMessage, onError }).closed;

  expect(error).toBeInstanceOf(WebrpcServerPanicError);
});

test("call onError with WebrpcStreamLostError on stream error", async () => {
  const api = new Chat("", createMockFetch({ errorAfter: 100 }));

  let error: WebrpcError | undefined;
  const onError = (err: WebrpcError) => {
    error = err;
  };
  await api.subscribeMessages(req, { onMessage, onError }).closed;

  expect(error).toBeInstanceOf(WebrpcStreamLostError);
});

test("call onError with WebrpcStreamLostError on stream timeout", async () => {
  // The client gives up on a stream after 11s without data or a heartbeat.
  vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
  const api = new Chat("", createMockFetch({ closeStream: false }));

  let received = 0;
  const onMessage = () => {
    received++;
  };
  let error: WebrpcError | undefined;
  const onError = (err: WebrpcError) => {
    error = err;
  };
  const { closed } = api.subscribeMessages(req, { onMessage, onError });

  await vi.waitFor(() => expect(received).toBe(data.length));
  vi.advanceTimersByTime(22 * 1000);
  await closed;

  expect(error).toBeInstanceOf(WebrpcStreamLostError);
});
