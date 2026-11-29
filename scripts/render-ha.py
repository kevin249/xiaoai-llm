"""Render one or two local Home Assistant packages from a deployment mapping."""
import argparse
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def checked(value, pattern, field):
    if not isinstance(value, str) or not re.fullmatch(pattern, value):
        raise ValueError(f"Invalid {field}")
    return value


def render(config):
    template = (ROOT / "home-assistant/speaker.package.yaml.in").read_text(encoding="utf-8")
    agents = {
        "conversation.extended_openai_conversation": config["deepseek"],
        "conversation.openai_conversation": config["chatgpt"],
    }
    for entity in agents.values():
        checked(entity, r"conversation\.[a-z0-9_]+", "agent")
    if len(set(agents.values())) != 2:
        raise ValueError("Choose distinct conversation agents")
    provider = checked(config["source"], r"opensubsonic--[A-Za-z0-9_-]+", "source")
    rooms = config["speakers"]
    roles = ("speaker_a", "speaker_b") if "speaker_b" in rooms else ("speaker_a",)
    if set(rooms) != set(roles):
        raise ValueError("Configure speaker_a and optionally speaker_b")
    has_peer = len(roles) == 2
    template = re.sub(r"^# IF_PEER\n(.*?)^# END_PEER\n",
                      lambda m: m[1] if has_peer else "", template,
                      flags=re.MULTILINE | re.DOTALL)
    domains = {"native": "media_player", "player": "media_player", "conversation": "sensor", "say": "text"}
    names = []
    endpoints = {}
    for role in roles:
        names.append(checked(rooms[role]["spoken_name"], r"[\u3400-\u9fffA-Za-z0-9]{1,20}", "spoken_name"))
        for field, domain in domains.items():
            endpoints[f"{domain}.{role}_{field}"] = checked(rooms[role][field], domain + r"\.[a-z0-9_]+", field)
    if len(set(names)) != len(roles) or len(set(endpoints.values())) != len(endpoints):
        raise ValueError("Each speaker and playback endpoint needs a distinct mapping")
    mapping = {**agents, **endpoints, "SPOKEN_ROOMS": "|".join(names), "opensubsonic--YOUR_INSTANCE": provider}
    if not has_peer:
        # A local search failure speaks on the only configured speaker.
        mapping["text.no_peer_say"] = rooms["speaker_a"]["say"]
    pattern = re.compile("|".join(re.escape(key) for key in mapping))
    return {
        role: pattern.sub(lambda m: mapping[m.group()], template.replace("SELF", role).replace("PEER", peer))
        for role, peer in zip(roles, reversed(roles) if has_peer else ("no_peer",))
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    parser.add_argument("--out", type=Path, default=ROOT / "generated")
    args = parser.parse_args()
    packages = render(json.loads(args.config.read_text(encoding="utf-8")))
    args.out.mkdir(exist_ok=True, parents=True)
    paths = {role: args.out / f"xiaoseek_{role}.yaml" for role in packages}
    if any(path.exists() for path in paths.values()):
        parser.error("Output already exists. Choose a new --out directory.")
    for role, path in paths.items():
        with path.open("x", encoding="utf-8", newline="\n") as file:
            file.write(packages[role])


if __name__ == "__main__":
    main()
