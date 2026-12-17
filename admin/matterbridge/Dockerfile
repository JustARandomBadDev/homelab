FROM luligu/matterbridge:3.11.7@sha256:af4509ae66f3a154759ea2a860d6c0904a03ecca9a7539781d7000ac928b2029

RUN npm install --global --no-fund --no-audit --ignore-scripts --omit=dev matterbridge-webhooks@1.4.1 \
    && npm cache clean --force
COPY patch-webhooks.mjs /tmp/patch-webhooks.mjs
RUN node /tmp/patch-webhooks.mjs "$(npm root -g)/matterbridge-webhooks/dist/fetch.js" \
    && rm /tmp/patch-webhooks.mjs
