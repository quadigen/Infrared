import type { Metadata } from 'next';
import { Inter } from 'next/font/google';
import { Provider } from '@/components/provider';
import './global.css';

const inter = Inter({
  subsets: ['latin'],
});

const logoURL =
  'https://github.com/user-attachments/assets/ab316a38-d654-4f8d-9bbc-73e657e57cb3';

export const metadata: Metadata = {
  title: {
    default: 'Infrared',
    template: '%s | Infrared',
  },
  description:
    'Luau API reference for Infrared libraries: FFI, file system, SDL3, Skia, and Vulkan.',
  icons: {
    icon: logoURL,
  },
};

export default function Layout({ children }: LayoutProps<'/'>) {
  return (
    <html lang="en" className={inter.className} suppressHydrationWarning>
      <body className="flex min-h-screen flex-col">
        <Provider>{children}</Provider>
      </body>
    </html>
  );
}
