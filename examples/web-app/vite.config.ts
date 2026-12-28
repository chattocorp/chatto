import { defineConfig } from 'vite';
import { settings } from './config.ts';

// In Geordi, offset 7 is available for TCP. LiveKit uses UDP there.
const port = process.env.GEORDI_PORT ? Number(process.env.GEORDI_PORT) + 7 : 4173;
const { metadata, ...config } = settings(
  process.env.APP_ORIGIN ?? `http://127.0.0.1:${port}`,
  process.env.CHATTO_URL ??
    process.env.CHATTO_DEV_CHATTO_URL ??
    'http://chatto.local.localhost:4000'
);
const json = JSON.stringify(metadata);
const local = {
  host: '127.0.0.1',
  port: Number(new URL(config.appOrigin).port) || port,
  allowedHosts: [new URL(config.appOrigin).hostname],
  strictPort: true
};

export default defineConfig({
  server: local,
  preview: local,
  define: { __CONFIG__: JSON.stringify(config) },
  build: {
    rolldownOptions: {
      input: ['index.html', 'callback.html'],
      // Cache generated protocol types separately from the app.
      output: { codeSplitting: { groups: [{ name: 'protocol', test: /api-types/ }] } }
    }
  },
  plugins: [
    {
      name: 'client-metadata',
      configureServer(server) {
        server.middlewares.use('/client.json', (_req, res) => {
          res.setHeader('Content-Type', 'application/json');
          res.end(json);
        });
      },
      generateBundle() {
        this.emitFile({ type: 'asset', fileName: 'client.json', source: json });
      }
    }
  ]
});
