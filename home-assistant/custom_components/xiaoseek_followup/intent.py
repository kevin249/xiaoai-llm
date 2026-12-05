"""Conservative second check after the selected agent explicitly asks for a reply."""
import re

MARKER = "[[XIAOSEEK_ASK]]"

def direct_question(answer):
    text = answer.strip()
    if not text.endswith(("？", "?")):
        return False
    tail = re.split(r"[。！？!?；;\n]", text[:-1])[-1].strip()
    if not tail or re.search(r"难道|岂(?:不|能|会)|何尝|何必|有谁不|谁(?:会|能|又能)不|怎么可能|这不是|这不就是|比如|例如|举例|反问|示例|引文|[「『“‘\"：:]", tail):
        return False
    return True
