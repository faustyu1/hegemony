"""Validate the specification and run its response schemas on game fixtures."""
import json
import sys
from pathlib import Path

import yaml
from jsonschema import Draft202012Validator, FormatChecker
from openapi_spec_validator import validate

spec = yaml.safe_load(Path(__file__).with_name("openapi.yaml").read_text())
validate(spec)
samples = json.loads(Path(sys.argv[1]).read_text())
failures = 0
for path, bodies in samples.items():
    response = spec["paths"][path]["get"]["responses"]["200"]
    rule = response["content"]["application/json"]["schema"]
    validator = Draft202012Validator(
        dict(components=spec["components"], **rule), format_checker=FormatChecker()
    )
    for body in bodies:
        for error in validator.iter_errors(body):
            failures += 1
            print(path, error.json_path, error.message[:180])
if failures:
    raise SystemExit(1)
print(f"OpenAPI OK, {sum(map(len, samples.values()))} responses from {len(samples)} routes")
