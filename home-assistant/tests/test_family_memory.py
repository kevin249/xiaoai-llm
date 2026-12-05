import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "custom_components" / "xiaoseek_memory"))
from memory import HouseholdMemory


class FamilyMemoryTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.path = Path(temporary.name) / "family.sqlite"
        self.db = HouseholdMemory(self.path)

    def test_rates(self):
        self.assertEqual(self.db.rate("x08e"), 10)
        for rate in range(5, 16):
            self.assertEqual(self.db.rate("x08e", rate), rate)
        self.assertEqual(self.db.rate_command("x08e","快一点"), 15)
        self.assertEqual(self.db.rate_command("x08e","语速调到零点五倍"), 5)
        self.assertEqual(self.db.rate_command("x08e","慢一点"), 5)
        self.assertEqual(HouseholdMemory(self.path).rate("x08e"), 5)
        self.assertEqual(self.db.rate("lx04"), 10)
        self.assertEqual(self.db.rate_command("lx04","快一点"), 11)
        self.assertEqual(self.db.rate_command("x08e","恢复正常语速"), 10)
        self.assertEqual(self.db.rate_command("x08e","恢复默认语速"), 10)
        for invalid in (4, 16):
            with self.assertRaises(ValueError):
                self.db.rate("x08e", invalid)
        with self.assertRaises(ValueError):
            self.db.rate_command("x08e","语速调到零点四倍")

    def test_retrieval_after_restart_and_delete(self):
        self.db.remember("x08e","a","chatgpt","旧书怎么整理","按出版年份。","first")
        self.db.remember("x08e","a","chatgpt","旧书怎么整理","重复回调。","first")
        self.db.remember("lx04","a","deepseek","明天准备什么","准备雨伞。","second")
        db = HouseholdMemory(self.path)
        self.assertEqual(len(db.recent()), 2)
        self.assertEqual(db.search("关于整理旧书的建议")[0]["answer"], "按出版年份。")
        self.assertEqual(db.recent("x08e","chatgpt","first")[0]["turn"], "a")
        db.forget("x08e","a")
        self.assertEqual(db.search("整理旧书"), [])
        self.assertEqual(len(db.recent()), 1)
