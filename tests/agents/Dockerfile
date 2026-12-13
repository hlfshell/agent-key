FROM golang:1.26.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY internal/attention ./internal/attention
COPY internal/device ./internal/device
COPY internal/setup ./internal/setup
COPY tests/agents/bridge ./tests/agents/bridge
RUN CGO_ENABLED=0 go build -trimpath -o /bin/agentkey-test ./tests/agents/bridge

FROM node:22-bookworm AS runtime
RUN python3 --version && git --version
WORKDIR /opt/agent-key

FROM runtime AS claude-cli
RUN npm install --global @anthropic-ai/claude-code@2.1.238 && claude --version && npm cache clean --force

FROM runtime AS opencode-cli
RUN npm install --global opencode-ai@1.18.21 \
    && npm install --prefix /opt/agent-key/opencode-deps --save-exact @opencode-ai/plugin@1.18.21 \
    && opencode --version && npm cache clean --force

FROM claude-cli AS claude
COPY --from=build ["/bin/agentkey-test", "/opt/agent-key/test tools/agentkey"]
COPY tests/agents/*.py ./
USER node
CMD ["python3", "-u", "test_agents.py", "claude"]

FROM opencode-cli AS opencode
COPY --from=build ["/bin/agentkey-test", "/opt/agent-key/test tools/agentkey"]
COPY tests/agents/*.py ./
USER node
CMD ["python3", "-u", "test_agents.py", "opencode"]
