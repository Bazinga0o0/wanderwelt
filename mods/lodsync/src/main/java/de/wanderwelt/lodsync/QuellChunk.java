package de.wanderwelt.lodsync;

/** Ein Chunk aus einer Quelle: Koordinaten, Zeitstempel (Sekunden) und die noch komprimierten Rohdaten. */
public record QuellChunk(int chunkX, int chunkZ, long zeit, RegionDatei.Roh roh) {
}
