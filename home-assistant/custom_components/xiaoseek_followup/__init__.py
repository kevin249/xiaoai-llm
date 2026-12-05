"""Tie a model question to the actual end of its final spoken segment."""
import asyncio
from hashlib import sha256
import re

from aiohttp import web
import voluptuous as vol
from homeassistant.helpers import config_validation as cv
from homeassistant.components import webhook
from homeassistant.core import SupportsResponse

from .intent import direct_question

DOMAIN = "xiaoseek_followup"
CONFIG_SCHEMA = vol.Schema({DOMAIN: {cv.slug: cv.string}}, extra=vol.ALLOW_EXTRA)


async def async_setup(hass, config):
    rooms = config[DOMAIN]
    pending = {}

    def handler_for(room):
        async def on_finished(hass, webhook_id, request):
            if request.content_length is None or request.content_length > 256:
                return web.json_response({"listen": False})
            data = await request.json()
            ticket = pending.get(room)
            accepted = (
                isinstance(data, dict) and ticket is not None
                and not ticket[2].done() and data.get("turn") == ticket[0]
                and data.get("digest") == ticket[1]
            )
            if accepted:
                ticket[2].set_result(True)
            return web.json_response({"listen": accepted})
        return on_finished

    for room, secret in rooms.items():
        key = sha256(("xiaoseek-followup-v1/" + secret).encode()).hexdigest()
        webhook.async_register(hass, DOMAIN, room, key, handler_for(room),
                               local_only=True, allowed_methods=["POST"])

    async def play_final(call):
        d = call.data
        room, chunk, turn = d["room"], d["chunk"], d["turn"]
        if room not in rooms:
            raise ValueError("Unknown XiaoSeek speaker")
        async def speak():
            await hass.services.async_call("text", "set_value", {
                "entity_id": d["speaker"], "value": chunk,
            }, blocking=True, context=call.context)

        if not (re.fullmatch(r"[0-9a-f]{16}", turn)
                and direct_question(d["answer"]) and chunk.strip().endswith(("？", "?"))):
            await speak()
            return {"listen": False}
        future = asyncio.get_running_loop().create_future()
        ticket = (turn, sha256(chunk.strip().encode()).hexdigest(), future)
        previous = pending.get(room)
        if previous and not previous[2].done():
            previous[2].set_result(False)
        pending[room] = ticket
        try:
            await speak()
            async with asyncio.timeout(120):
                return {"listen": await future}
        except TimeoutError:
            return {"listen": False}
        finally:
            if pending.get(room) is ticket:
                del pending[room]

    hass.services.async_register(DOMAIN, "play_final", play_final,
                                 supports_response=SupportsResponse.ONLY)
    return True
