"""Adapt the Kokoro INT8 model for DirectML using onnx==1.17.0."""

import argparse
import onnx


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("original")
    parser.add_argument("output")
    args = parser.parse_args()
    model = onnx.load(args.original)
    changed = 0
    for node in model.graph.node:
        if node.op_type != "ConvTranspose":
            continue
        attrs = {a.name: a for a in node.attribute}
        if "output_padding" not in attrs:
            continue
        if list(attrs["output_padding"].ints) != [1] or list(attrs["pads"].ints) != [1, 1]:
            raise ValueError("Unexpected Kokoro padding")
        # Keep one more output sample by trimming one fewer at the right edge.
        node.attribute.remove(attrs["output_padding"])
        attrs["pads"].ints[1] = 0
        changed += 1
    if changed != 3:
        raise ValueError("Expected three Kokoro upsampling layers")
    onnx.save(model, args.output)


if __name__ == "__main__":
    main()
