# vector-storage

## Purpose

Store local embeddings as derived data beside the authoritative tool catalog.

## Requirements

### Requirement: Rebuildable vector cache

Ozy SHALL associate every cached vector with a tool reference, model version, and a hash of the embedding text. Search SHALL use exact cosine scoring of normalized vectors. A reference or server filter SHALL limit the candidates that are scored.

#### Scenario: Text changes without schema changes
- **WHEN** the catalog changes the embedding text of an existing tool
- **THEN** search refreshes that vector before using it

#### Scenario: The catalog exists but there is no compatible cache
- **WHEN** the cache is missing, invalid, or built for another model version
- **THEN** Ozy can regenerate it from the catalog without connecting to downstream servers

#### Scenario: A tool is removed from the catalog
- **WHEN** Ozy refreshes the vector cache after a tool is removed
- **THEN** it drops that tool's cached vector
