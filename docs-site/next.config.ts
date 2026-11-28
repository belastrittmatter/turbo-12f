import type { NextConfig } from 'next';
import { createMDX } from 'fumadocs-mdx/next';

const withMDX = createMDX();

const config: NextConfig = {
  output: 'export',
  trailingSlash: true,
  reactStrictMode: true,
  allowedDevOrigins: [
    '127.0.0.1',
    '[::1]',
    '10.*.*.*',
    '172.*.*.*',
    '192.168.*.*',
    '100.*.*.*',
    '*.local',
    ...(process.env.ALLOWED_DEV_ORIGINS?.split(',').map((s) => s.trim()).filter(Boolean) ?? []),
  ],
  images: {
    unoptimized: true,
  },
  turbopack: {
    root: import.meta.dirname,
  },
};

export default withMDX(config);
