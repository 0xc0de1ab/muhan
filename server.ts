import express from 'express';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { WebSocketServer } from 'ws';
import { MudWorld } from './server/mudEngine.ts';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const PORT = Number(process.env.PORT || 3000);
const HOST = '0.0.0.0';
const isProd = process.env.NODE_ENV === 'production';

async function startServer() {
  const app = express();
  const server = http.createServer(app);
  const world = new MudWorld();

  app.get('/api/health', (_req, res) => {
    res.json({
      status: 'ok',
      ...world.getStats(),
    });
  });

  const MAX_CONNECTIONS = 256;
  const MAX_PAYLOAD_BYTES = 16 * 1024;
  const MAX_LINE_BUFFER = 4096;
  const MAX_LINES_PER_FRAME = 20;
  const MAX_WS_BUFFERED_BYTES = 1024 * 1024;
  const HEARTBEAT_MS = 30_000;

  // WebSocket MUD server multiplexed on the same port 3000 under /ws
  const wss = new WebSocketServer({
    noServer: true,
    maxPayload: MAX_PAYLOAD_BYTES,
  });

  const aliveSockets = new WeakMap<object, boolean>();

  const heartbeat = setInterval(() => {
    for (const ws of wss.clients) {
      if (aliveSockets.get(ws) === false) {
        ws.terminate();
        continue;
      }
      aliveSockets.set(ws, false);
      ws.ping();
    }
  }, HEARTBEAT_MS);
  heartbeat.unref();

  server.on('close', () => {
    clearInterval(heartbeat);
  });

  server.on('upgrade', (request, socket, head) => {
    const pathname = new URL(request.url || '/', `http://${request.headers.host || 'localhost'}`).pathname;
    if (pathname === '/ws' || pathname === '/ws/') {
      if (wss.clients.size >= MAX_CONNECTIONS) {
        socket.write('HTTP/1.1 503 Service Unavailable\r\nConnection: close\r\n\r\n');
        socket.destroy();
        return;
      }
      wss.handleUpgrade(request, socket, head, (ws) => {
        wss.emit('connection', ws, request);
      });
      return;
    }
    socket.destroy();
  });

  wss.on('connection', (ws) => {
    aliveSockets.set(ws, true);
    ws.on('pong', () => {
      aliveSockets.set(ws, true);
    });

    let buffer = '';
    let cleanedUp = false;
    const sessionId = world.attachSession({
      send: (text) => {
        if (ws.readyState !== ws.OPEN) return;
        if (ws.bufferedAmount > MAX_WS_BUFFERED_BYTES) {
          ws.terminate();
          return;
        }
        ws.send(text);
      },
      close: () => {
        if (ws.readyState === ws.OPEN || ws.readyState === ws.CONNECTING) {
          ws.close();
        }
      },
    });

    ws.on('message', (data) => {
      const chunk = data.toString('utf8');
      if (buffer.length + chunk.length > MAX_LINE_BUFFER) {
        buffer = (buffer + chunk).slice(-MAX_LINE_BUFFER);
      } else {
        buffer += chunk;
      }
      const lines = buffer.split(/\r?\n/);
      buffer = lines.pop() ?? '';
      const count = Math.min(lines.length, MAX_LINES_PER_FRAME);
      for (let i = 0; i < count; i++) {
        world.handleLine(sessionId, lines[i]);
      }
    });

    const cleanup = () => {
      if (cleanedUp) return;
      cleanedUp = true;
      buffer = '';
      world.detachSession(sessionId);
    };

    ws.on('close', cleanup);
    ws.on('error', cleanup);
  });

  if (isProd) {
    const distDir = path.resolve(__dirname, 'dist');
    app.use(express.static(distDir));
    app.get('/{*splat}', (_req, res) => {
      res.sendFile(path.join(distDir, 'index.html'));
    });
  } else {
    const { createServer: createViteServer } = await import('vite');
    const vite = await createViteServer({
      configFile: path.resolve(__dirname, 'webui/vite.config.js'),
      root: path.resolve(__dirname, 'webui'),
      server: {
        middlewareMode: true,
        hmr: false,
      },
      appType: 'spa',
    });
    app.use(vite.middlewares);
  }

  server.listen(PORT, HOST, () => {
    console.log(`Muhan MUD Web Server running at http://${HOST}:${PORT} (WS: /ws)`);
  });
}

startServer().catch((err) => {
  console.error('Failed to start Muhan server:', err);
  process.exit(1);
});
