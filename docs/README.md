# Infrared documentation

This directory contains the Infrared documentation site. The public reference is organized around the Luau libraries available through require.

## Preview the site

~~~bash
cd docs
npm ci
npm run dev
~~~

Open http://localhost:3000.

## Check a change

~~~bash
npm run types:check
npm run build
~~~

The site uses a static export. Edit the source pages under content/docs and the home page under app/(home); generated files in out/ are build output.
