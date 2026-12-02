# The cage image of web projects (web-blog, web-app, web-3d, freeform): node 26 and Playwright's Chromium for QC E2E, so a browser runs
# with no network. The Playwright version must equal the one the web template pins (catalogue/templates/web-react, web-3d and freeform).
#   docker build -t t12-web-blog:2 -f container/web-blog.Dockerfile container
# DEBIAN_MIRROR replaces deb.debian.org/debian (not debian-security) when it is slow from the Docker VM (for
# example http://opensource.xtdv.net).
FROM node:26.13.1-bookworm
ARG DEBIAN_MIRROR=http://deb.debian.org
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
RUN sed -i "s|http://deb.debian.org/debian\$|${DEBIAN_MIRROR}/debian|" /etc/apt/sources.list.d/debian.sources \
 && npx -y playwright@1.65.1 install --with-deps chromium \
 && chmod -R a+rX /ms-playwright \
 && rm -rf /root/.npm /var/lib/apt/lists/*
