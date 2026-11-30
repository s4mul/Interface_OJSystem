// Shared SSE transport. Callers choose a channel; authentication stays in routes.
function createSseHub({ heartbeatMs = 15000, maxBufferedBytes = 1024 * 1024 } = {}) {
    const channels = new Map();

    function open(req, res, channel, { onClose } = {}) {
        res.set({
            'Content-Type': 'text/event-stream',
            'Cache-Control': 'no-cache, no-transform',
            Connection: 'keep-alive',
            'X-Accel-Buffering': 'no',
        });
        res.flushHeaders();
        let closed = false;
        let heartbeat;
        const connections = channels.get(channel) ?? new Set();
        const connection = { send, close };

        function close() {
            if (closed) return;
            closed = true;
            clearInterval(heartbeat);
            connections.delete(connection);
            if (!connections.size && channels.get(channel) === connections) channels.delete(channel);
            res.removeListener('close', close);
            res.removeListener('error', close);
            if (!res.destroyed && !res.writableEnded) res.end();
            onClose?.();
        }

        function write(frame) {
            if (closed || res.destroyed || res.writableEnded || res.writableLength > maxBufferedBytes) {
                close();
                return false;
            }
            try { res.write(frame); return true; }
            catch { close(); return false; }
        }

        function send(data, eventName) {
            const event = eventName ? `event: ${eventName}\n` : '';
            return write(`${event}data: ${JSON.stringify(data)}\n\n`);
        }

        connections.add(connection);
        channels.set(channel, connections);
        res.once('close', close);
        res.once('error', close);
        write('retry: 2000\n\n');
        if (!closed) {
            heartbeat = setInterval(() => write(': keep-alive\n\n'), heartbeatMs);
            heartbeat.unref?.();
        }
        return connection;
    }

    function publish(channel, data, { end = false } = {}) {
        for (const connection of [...(channels.get(channel) ?? [])]) {
            connection.send(data);
            if (end) connection.close();
        }
    }

    return { open, publish };
}

const sse = createSseHub();
const submissionChannel = (id) => `submission:${id}`;
const progressChannel = (groupId) => `group:${groupId}:progress`;
module.exports = { createSseHub, sse, submissionChannel, progressChannel };
