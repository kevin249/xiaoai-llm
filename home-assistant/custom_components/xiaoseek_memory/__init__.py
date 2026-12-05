"""Shared family memory and per-device playback settings."""
import voluptuous as vol
from urllib.parse import urlsplit
from homeassistant.core import SupportsResponse
from homeassistant.helpers import config_validation as cv
from .memory import HouseholdMemory, reference_text

DOMAIN = "xiaoseek_memory"
CONFIG_SCHEMA = vol.Schema({DOMAIN: vol.Any(None, {
    vol.Optional("speech_engines", default={}): {cv.slug: cv.entity_id}
})}, extra=vol.ALLOW_EXTRA)
room = vol.Required("room")
turn = vol.Required("turn")
key = vol.All(str, vol.Length(min=1, max=80))
question = vol.All(str, vol.Length(min=1, max=2000))


async def async_setup(hass, config):
    memory = await hass.async_add_executor_job(
        HouseholdMemory, hass.config.path("xiaoseek-family.sqlite3"))
    engines = (config[DOMAIN] or {}).get("speech_engines", {})

    async def recall(call):
        if call.data.get("can_adjust") and call.data.get("room"):
            try:
                rate = await hass.async_add_executor_job(memory.rate_command, call.data["room"], call.data["question"])
            except ValueError as exc:
                return {"turns": [], "reference": "", "confirmation": str(exc)}
            if rate is not None:
                return {"turns": [], "reference": "", "confirmation": f"语速已调为{rate / 10:.1f}倍。"}
        rows = await hass.async_add_executor_job(memory.search, call.data["question"])
        thread = call.data.get("conversation")
        if thread and call.data.get("room") and call.data.get("model"):
            prior = await hass.async_add_executor_job(memory.recent, call.data["room"], call.data["model"], thread, 3)
            seen = {(row["room"],row["turn"]) for row in prior}
            rows = prior[::-1] + [row for row in rows if (row["room"],row["turn"]) not in seen]
        return {"turns": rows, "reference": reference_text(rows)}

    async def history(call):
        rows = await hass.async_add_executor_job(memory.recent, call.data.get("room",""),
            call.data.get("model",""), call.data.get("conversation",""), call.data.get("limit",20))
        return {"turns": rows}

    async def save(call):
        d = call.data
        await hass.async_add_executor_job(memory.remember, d["room"], d["turn"],
            d["model"], d["question"], d["answer"], d.get("conversation", ""),
            d["created"].isoformat() if "created" in d else None)

    async def forget(call):
        await hass.async_add_executor_job(memory.forget, call.data["room"], call.data["turn"])

    async def set_rate(call):
        speed = call.data["speed"] * 10
        if abs(speed - round(speed)) > 0.000001:
            raise ValueError("请选择间隔 0.1 的语速档位")
        await hass.async_add_executor_job(memory.rate, call.data["room"], round(speed))

    async def playback(call):
        d = call.data
        speed = await hass.async_add_executor_job(memory.rate, d["room"])
        result = {"tenths": speed, "path": ""}
        if d["room"] in engines and speed != 10:
            from homeassistant.components import media_source, tts
            media_id = tts.generate_media_source_id(hass, d["answer"], engine=engines[d["room"]],
                options={"preferred_format": "wav", "preferred_sample_bytes": 2,
                         "preferred_sample_rate": 24000, "preferred_sample_channels": 1}, cache=False)
            media = await media_source.async_resolve_media(hass, media_id, None)
            url = urlsplit(media.url)
            if url.path.startswith("/api/tts_proxy/") and not url.query:
                result["path"] = url.path
        return result

    register = hass.services.async_register
    filters = {vol.Optional("room"): cv.slug, vol.Optional("model"): vol.In(["chatgpt","deepseek"]),
               vol.Optional("conversation"): str}
    register(DOMAIN, "history", history, schema=vol.Schema({**filters, vol.Optional("limit"): vol.All(int,vol.Range(min=1,max=100))}),
             supports_response=SupportsResponse.ONLY)
    register(DOMAIN, "recall", recall, schema=vol.Schema({**filters, vol.Required("question"): question,
        vol.Optional("can_adjust", default=False): cv.boolean}),
             supports_response=SupportsResponse.ONLY)
    register(DOMAIN, "remember", save, schema=vol.Schema({room: cv.slug, turn: key,
        vol.Required("model"): vol.In(["chatgpt","deepseek"]), vol.Required("question"): question,
        vol.Required("answer"): str, vol.Optional("conversation"): str,
        vol.Optional("created"): cv.datetime}))
    register(DOMAIN, "forget", forget, schema=vol.Schema({room: cv.slug, turn: key}))
    register(DOMAIN, "set_rate", set_rate, schema=vol.Schema({room: cv.slug,
        vol.Required("speed"): vol.All(vol.Coerce(float), vol.Range(min=0.5, max=1.5))}))
    register(DOMAIN, "playback", playback, schema=vol.Schema({room: cv.slug, vol.Required("answer"): str}),
             supports_response=SupportsResponse.ONLY)
    hass.states.async_set("binary_sensor.xiaoseek_family_memory", "on",
                          {"friendly_name": "XiaoSeek 家庭记忆就绪"})
    return True
