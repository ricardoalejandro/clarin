"""Compare PostgreSQL inventory, allowing one exact pg_dump round-trip rewrite."""
import json
import re
import hashlib
import posixpath


# Re-parsing a deparsed CHECK or index predicate can move a varchar[] -> text[]
# cast onto its individual constant elements. PostgreSQL preserves each element,
# order, comparison and every other character of the predicate in this rewrite.
_VARCHAR_LITERAL = r"'(?:[^']|'')*'::character varying"
_ARRAY_CAST = re.compile(r"\(ARRAY\[(" + _VARCHAR_LITERAL + r"(?:, " + _VARCHAR_LITERAL + r")*)\]\)::text\[\]")


def normalize_inventory(rows):
    def normalize(row):
        if row[0] not in ('constraint','index'):
            return row
        position = 4 if row[0] == 'constraint' else 3

        def move_cast(match):
            values = re.findall(_VARCHAR_LITERAL, match.group(1))
            return 'ARRAY[' + ', '.join('(' + value + ')::text' for value in values) + ']'

        result = row.copy()
        result[position] = _ARRAY_CAST.sub(move_cast, row[position])
        return result

    return sorted((normalize(row) for row in rows),key=lambda row: json.dumps(row,ensure_ascii=True))


def object_references(pg):
    """Hash only the reference and size evidence needed for a MinIO comparison."""
    rows=pg.query("""
    WITH refs AS (
        SELECT object_key,status='active' AND deleted_at IS NULL AS active,size_bytes FROM public.storage_objects
        UNION ALL
        SELECT object_key,status='active' AND deleted_at IS NULL,size_bytes FROM public.media_assets
    )
    SELECT json_build_array(object_key,bool_or(active),array_agg(DISTINCT size_bytes)
           FILTER (WHERE size_bytes>0)) FROM refs WHERE object_key IS NOT NULL AND object_key<>''
    GROUP BY object_key;
    """,timeout=300)
    result={}
    for row in rows.splitlines():
        key,active,sizes=json.loads(row)
        # Same bucket rule as storage.IsPrivateObjectKey. The object name itself
        # stays byte-exact in the fingerprint, including any historical whitespace.
        parts=posixpath.normpath('/'+key.strip()).lstrip('/').split('/')
        bucket='clarin-media-private' if len(parts)>=3 and parts[1]=='_private' else 'clarin-media'
        signature=hashlib.sha256(bucket.encode()+b'\0'+key.encode()).hexdigest()
        result[signature]={'active':active,'sizes':sorted(sizes or [])}
    return result
