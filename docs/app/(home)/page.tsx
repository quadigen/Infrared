import Link from 'next/link';
import { InstallCommand } from '@/components/install-command';

const logoURL =
  'https://github.com/user-attachments/assets/ab316a38-d654-4f8d-9bbc-73e657e57cb3';

const libraries = [
  {
    name: 'FFI',
    path: '/docs/ffi',
    summary: 'Call functions from native C libraries.',
  },
  {
    name: 'File system',
    path: '/docs/fs',
    summary: 'Work with files and directories.',
  },
  {
    name: 'Networking',
    path: '/docs/net',
    summary: 'Send HTTP requests and use WebSocket clients.',
  },
  {
    name: 'Audio',
    path: '/docs/audio',
    summary: 'Load sounds and control playback.',
  },
  {
    name: 'Task Scheduler',
    path: '/docs/task',
    summary: 'Schedule cooperative Luau coroutines.',
  },
  {
    name: 'Embedded files',
    path: '/docs/embed',
    summary: 'Read assets packaged with your application.',
  },
  {
    name: 'Luau',
    path: '/docs/luau',
    summary: 'Compile source and create another VM.',
  },
  {
    name: 'SDL3',
    path: '/docs/sdl3',
    summary: 'Create windows and handle input.',
  },
  {
    name: 'Skia',
    path: '/docs/skia',
    summary: 'Draw on canvases and save PNG images.',
  },
  {
    name: 'Vulkan',
    path: '/docs/vulkan',
    summary: 'Discover GPUs, manage buffers, and submit commands.',
  },
];

export default function HomePage() {
  return (
    <main className="min-h-screen">
      <section className="relative overflow-hidden border-b">
        <div
          className="pointer-events-none absolute inset-0"
          style={{
            background:
              'radial-gradient(ellipse at 50% 20%, rgba(239,68,68,0.13), transparent 48%)',
          }}
        />

        <div className="relative mx-auto flex max-w-4xl flex-col items-center px-6 pb-24 pt-20 text-center sm:pt-28">
          <img
            src={logoURL}
            alt="Infrared runtime logo"
            width={192}
            height={192}
            className="mb-8 h-36 w-36 object-contain sm:h-48 sm:w-48"
          />

          <p className="text-xs font-semibold uppercase tracking-[0.28em] text-primary">
            Luau, with room to build
          </p>

          <h1 className="mt-4 text-5xl font-bold tracking-tight sm:text-7xl">
            Infrared
          </h1>

          <p className="mt-6 max-w-2xl text-lg leading-8 text-muted-foreground sm:text-xl">
            A familiar Luau environment with a practical set of libraries for
            native code, files, graphics, and more.
          </p>

          <div className="mt-9 flex flex-wrap justify-center gap-3">
            <Link
              href="/docs"
              className="rounded-lg bg-primary px-6 py-3 text-sm font-semibold text-primary-foreground transition-opacity hover:opacity-85"
            >
              Explore the libraries
            </Link>
            <a
              href="https://github.com/quadigen/Infrared"
              target="_blank"
              rel="noreferrer"
              className="rounded-lg border px-6 py-3 text-sm font-medium transition-colors hover:bg-muted"
            >
              View source
            </a>
          </div>

          <div className="mt-10 flex w-full justify-center">
            <InstallCommand />
          </div>

          <div className="mt-6 rounded-xl border bg-card/80 px-5 py-4 text-left shadow-sm">
            <p className="mb-2 text-xs font-medium text-muted-foreground">
              One way to get started
            </p>
            <pre className="overflow-x-auto text-sm"><code>{'local sdl = require("@infrared/sdl")\nlocal window = sdl.createWindow("Hello", 800, 600)'}</code></pre>
          </div>
        </div>
      </section>

      <section className="mx-auto max-w-6xl px-6 py-20">
        <div className="mb-8">
          <p className="text-xs font-semibold uppercase tracking-[0.22em] text-primary">
            Built in
          </p>
          <h2 className="mt-3 text-3xl font-semibold tracking-tight">
            Libraries for your Luau scripts
          </h2>
          <p className="mt-3 max-w-2xl leading-7 text-muted-foreground">
            Each library is available through require. Pick a guide to see its
            functions, arguments, and examples.
          </p>
        </div>

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {libraries.map((library) => (
            <Link
              key={library.path}
              href={library.path}
              className="group rounded-xl border bg-card p-5 transition-colors hover:border-primary/50 hover:bg-muted/40"
            >
              <div className="flex items-center justify-between gap-4">
                <h3 className="font-semibold">{library.name}</h3>
                <span className="text-sm text-muted-foreground transition-transform group-hover:translate-x-1">
                  →
                </span>
              </div>
              <p className="mt-2 text-sm leading-6 text-muted-foreground">
                {library.summary}
              </p>
            </Link>
          ))}
        </div>

        <div className="mt-12 grid gap-3 sm:grid-cols-3">
          {[
            {
              name: 'Install Infrared',
              path: '/docs/install',
              summary: 'Set up the runtime on your operating system.',
            },
            {
              name: 'Projects and native imports',
              path: '/docs/projects',
              summary: 'Configure native C and C++ dependencies.',
            },
            {
              name: 'Command line',
              path: '/docs/cli',
              summary: 'Run scripts, compile bytecode, and bundle apps.',
            },
          ].map((item) => (
            <Link
              key={item.path}
              href={item.path}
              className="rounded-xl border p-5 transition-colors hover:border-primary/50 hover:bg-muted/40"
            >
              <h3 className="font-semibold">{item.name}</h3>
              <p className="mt-2 text-sm leading-6 text-muted-foreground">
                {item.summary}
              </p>
            </Link>
          ))}
        </div>

        <div className="mt-12 rounded-xl border p-6 sm:flex sm:items-center sm:justify-between">
          <div>
            <p className="text-xs font-semibold uppercase tracking-[0.22em] text-primary">
              Language extensions
            </p>
            <h2 className="mt-2 text-xl font-semibold">Transpiler rules</h2>
            <p className="mt-2 max-w-2xl text-sm leading-6 text-muted-foreground">
              Learn the FFI import syntax, struct declarations, supported field
              types, defaults, and constructor shorthand.
            </p>
          </div>
          <Link
            href="/docs/transpiler"
            className="mt-5 inline-flex shrink-0 items-center rounded-lg border px-4 py-2 text-sm font-medium transition-colors hover:bg-muted sm:mt-0"
          >
            Read the guide
          </Link>
        </div>
      </section>

      <footer className="border-t">
        <div className="mx-auto flex max-w-6xl flex-col gap-3 px-6 py-7 text-sm text-muted-foreground sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-center gap-2">
            <img src={logoURL} alt="" width={22} height={22} className="h-5 w-5 object-contain" />
            <span className="font-medium text-foreground">Infrared</span>
          </div>
          <span>Documentation for the libraries you use from Luau.</span>
        </div>
      </footer>
    </main>
  );
}
