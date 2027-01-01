import unittest

import compare


class Measure(unittest.TestCase):
    def test_places_and_auc(self):
        emb = {"q": [1.0, 0.0], "near": [0.8, 0.6], "far": [0.0, 1.0], "nearer": [1.0, 0.0]}
        good = compare.measure([("q", "near", ["far"])], emb)
        self.assertEqual((good["own"], good["pool"], good["mrr"], good["auc"]), (1, 1, 1.0, 1.0))
        bad = compare.measure([("q", "near", ["nearer", "far"])], emb)
        self.assertEqual((bad["own"], bad["pool"], bad["mrr"], bad["auc"]), (0, 0, 0.5, 0.5))

    def test_a_tie_is_not_a_win(self):
        emb = {"q": [1.0], "a": [1.0], "b": [1.0]}
        self.assertEqual(compare.measure([("q", "a", ["b"])], emb)["own"], 0)

    def test_sets_are_whole(self):
        for label, cases in compare.sets():
            self.assertEqual(len(cases), 40, label)
            for q, like, unlike in cases:
                self.assertEqual(len(unlike), 3, q)
                self.assertEqual(len({q, like, *unlike}), 5, q)


if __name__ == "__main__":
    unittest.main()
