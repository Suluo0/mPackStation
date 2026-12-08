"""Read-only baseline and corpus capture for architecture experiments.

Uses the standard development backend and pins every page to one published
generation. No rebuild, parsing, service start, or database write is performed.
"""
import argparse
import hashlib
import json
import math
import statistics
import time
import urllib.parse
import urllib.request
from datetime import datetime
from pathlib import Path
from zoneinfo import ZoneInfo


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--pack', required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--corpus', action='store_true')
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    endpoint = f'http://127.0.0.1:18872/api/packs/{urllib.parse.quote(args.pack, safe="")}/catalog/resources'

    def read(params):
        started = time.perf_counter()
        with urllib.request.urlopen(endpoint + '?' + urllib.parse.urlencode(params), timeout=30) as response:
            data = response.read()
        return json.loads(data), (time.perf_counter() - started) * 1000, len(data)

    scope = dict(kind='item_model', registry='item', locale='zh_cn', limit=200)
    first, _, _ = read(dict(scope, total=1))
    generation = first['generation']
    scope['generation'] = generation
    cases = {
        'id_page': {},
        'name_page': {'sort': 'name'},
        'chinese': {'q': '竹门'},
        'pinyin': {'q': 'zhumen'},
        'recipe_output': {'kind': 'recipe', 'registry': 'recipe', 'relatedTo': 'minecraft:bamboo_door', 'relatedRegistry': 'item', 'role': 'output'},
    }
    results = {}
    for name, params in cases.items():
        observations = []
        for _ in range(7):
            page, elapsed, size = read(dict(scope, limit=20, **params))
            assert page['generation'] == generation
            observations.append({'ms': elapsed, 'bytes': size, 'rows': len(page['resources'])})
        times = [row['ms'] for row in observations]
        results[name] = {
            'samples': observations, 'median_ms': statistics.median(times),
            'p95_ms': sorted(times)[math.ceil(len(times) * .95) - 1],
        }
    report = {
        'recorded_at': datetime.now(ZoneInfo('Asia/Hong_Kong')).isoformat(),
        'pack': args.pack, 'generation': generation,
        'scope': 'Repeated HTTP reads; first read included, OS/DB caches uncontrolled; seven samples per case, not an acceptance/load test.',
        'total_items': first['total'], 'http_reads': results,
    }
    if args.corpus:
        corpus = args.output / 'item-terms.jsonl'
        count, pages, started = 0, 0, time.perf_counter()
        seen, keys = set(), set()
        page = first
        with corpus.open('w', encoding='utf-8', newline='\n') as dest:
            while True:
                assert page['generation'] == generation
                for item in page['resources']:
                    assert item['keyId'] not in keys, 'duplicate key in fixed-generation pagination'
                    keys.add(item['keyId'])
                    dest.write(json.dumps({'id': item['id'], 'name': item['displayName']}, ensure_ascii=False) + '\n')
                    count += 1
                pages += 1
                cursor = page.get('nextCursor')
                if not cursor:
                    break
                assert cursor not in seen, 'repeated cursor'
                seen.add(cursor)
                page, _, _ = read(dict(scope, cursor=cursor))
        assert count == first['total'], (count, first['total'])
        report['corpus'] = {'file': corpus.name, 'rows': count, 'pages': pages, 'capture_seconds': time.perf_counter() - started, 'bytes': corpus.stat().st_size, 'sha256': hashlib.sha256(corpus.read_bytes()).hexdigest(), 'scope': 'Only published item IDs and resolved zh_cn names; excludes all other locales, pinyin, bodies, tags, recipes, icons and source definitions.'}
    (args.output / 'read-baseline.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print(json.dumps({'items': report['total_items'], 'generation': generation, 'median_ms': {key: round(value['median_ms'], 2) for key, value in results.items()}, 'corpus': report.get('corpus')}, ensure_ascii=False))


if __name__ == '__main__':
    main()
