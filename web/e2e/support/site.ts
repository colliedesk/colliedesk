import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import { expect } from '@playwright/test';
import type { Frame, Page } from '@playwright/test';

// aSite is a company's own site on another origin; show puts the help chat's widget code on its page. Its origin is
// localhost on a port of its own: same-site with the test servers (the port does not count), as a company's site and
// its help center under one domain are, so the chat's cookie (SameSite=Lax over plain http) reaches the frame.
export async function aSite() {
  let page = '<!doctype html><title>Shop</title><h1>Shop</h1>';
  const server = createServer((_request, response) => {
    response.setHeader('Content-Type', 'text/html; charset=utf-8');
    response.end(page);
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  return {
    origin: `http://localhost:${(server.address() as AddressInfo).port}`,
    show: (script: string, channel: string) => { page += `<script src="${script}" data-channel="${channel}" async></script>`; },
    close: () => server.close(),
  };
}

// openWidget presses the widget's button (it lives in a closed shadow root, so where it is drawn) and returns
// the chat's frame.
export async function openWidget(visitor: Page): Promise<Frame> {
  await expect.poll(() => visitor.evaluate(() => Boolean(document.querySelector('[data-colliedesk-chat-root]')))).toBe(true);
  const size = visitor.viewportSize()!;
  await visitor.mouse.click(size.width - 48, size.height - 48);
  await expect.poll(() => visitor.frames().some((frame) => frame.url().includes('/chat?embed=1'))).toBe(true);
  return visitor.frames().find((item) => item.url().includes('/chat?embed=1'))!;
}
