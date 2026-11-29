import { GeistMono } from 'geist/font/mono';
import { GeistSans } from 'geist/font/sans';
import type { Metadata } from 'next';
import { Noto_Sans, Noto_Sans_Mono } from 'next/font/google';
import { Provider } from '@/components/provider';
import './global.css';

const notoSans = Noto_Sans({
  subsets: ['latin', 'latin-ext', 'vietnamese', 'cyrillic', 'greek'],
  variable: '--font-noto-sans',
  display: 'swap',
});
const notoSansMono = Noto_Sans_Mono({
  subsets: ['latin', 'latin-ext', 'vietnamese', 'cyrillic', 'greek'],
  variable: '--font-noto-sans-mono',
  display: 'swap',
});

const siteOrigin =
  process.env.NEXT_PUBLIC_SITE_URL?.trim() ||
  (process.env.VERCEL_PROJECT_PRODUCTION_URL
    ? `https://${process.env.VERCEL_PROJECT_PRODUCTION_URL.trim()}`
    : '') ||
  (process.env.VERCEL_URL ? `https://${process.env.VERCEL_URL.trim()}` : '') ||
  'http://localhost:3000';

export const metadata: Metadata = {
  metadataBase: new URL(siteOrigin),
  title: {
    template: '%s | turbo-12f',
    default: 'turbo-12f | Software Factory Docs',
  },
  description:
    'Developer documentation for turbo-12f, a local Go software factory that turns plain requests into verified, human-signed releases.',
  icons: {
    icon: [
      { url: '/favicon.svg', type: 'image/svg+xml' },
      { url: '/favicon-32.png', sizes: '32x32', type: 'image/png' },
    ],
    apple: [{ url: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png' }],
    shortcut: '/favicon.svg',
  },
};

export default function Layout({ children }: LayoutProps<'/'>) {
  return (
    <html
      lang="en"
      className={`${GeistSans.variable} ${GeistMono.variable} ${notoSans.variable} ${notoSansMono.variable}`}
      suppressHydrationWarning
    >
      <body className="flex flex-col min-h-screen font-sans antialiased">
        <Provider>{children}</Provider>
      </body>
    </html>
  );
}
