import os
import socket
import sys

import uvicorn

from app.main import app


def main() -> None:
    host = "127.0.0.1"
    port = int(os.getenv("AI_ENGINE_PORT", "0"))

    sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    sock.bind((host, port))
    sock.listen(128)
    actual_port = sock.getsockname()[1]

    print(
        f'BEAR_LORE_AI_READY {{"service":"ai-engine","url":"http://{host}:{actual_port}"}}',
        flush=True,
    )

    config = uvicorn.Config(app, host=host, port=actual_port, log_level="info")
    server = uvicorn.Server(config)
    try:
        server.run(sockets=[sock])
    finally:
        sock.close()


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        sys.exit(0)
