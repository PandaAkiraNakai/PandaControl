#!/usr/bin/env python3
"""Genera los tonos de notificación de Panda Control.

Son melodías ORIGINALES sintetizadas al estilo del chip de sonido de la Game
Boy (onda de pulso al 25 % y 12,5 %, volumen en 16 escalones, eco corto). No
copian ninguna melodía de un juego: el repositorio es público y los sonidos
de los juegos tienen derechos de autor.

Uso:  python3 tools/tonos.py app/src/main/res/raw
Escribe tono_aviso.wav (avisos y alertas) y tono_sudo.wav (pedidos de sudo).
"""
import math
import struct
import sys
import wave
from pathlib import Path

RATE = 32000

# Notas: semitonos respecto de La4 (440 Hz).
NOTES = {"C": -9, "C#": -8, "D": -7, "D#": -6, "E": -5, "F": -4, "F#": -3,
         "G": -2, "G#": -1, "A": 0, "A#": 1, "B": 2}


def freq(name: str) -> float:
    """'E6' → Hz."""
    note, octave = name[:-1], int(name[-1])
    return 440.0 * 2 ** ((NOTES[note] + (octave - 4) * 12) / 12)


def pulse(f: float, seconds: float, duty: float = 0.25, vol: float = 1.0,
          decay: float = 0.0, vibrato: float = 0.0) -> list[float]:
    """Onda de pulso con volumen en 16 escalones, como el chip original."""
    out, phase = [], 0.0
    n = int(RATE * seconds)
    for i in range(n):
        t = i / RATE
        ff = f * (1 + vibrato * math.sin(2 * math.pi * 7 * t))
        phase = (phase + ff / RATE) % 1.0
        level = vol * max(0.0, 1 - decay * (i / n))
        level = round(level * 15) / 15          # escalones de 4 bits
        out.append((1.0 if phase < duty else -1.0) * level)
    # Unos milisegundos de entrada y salida: sin esto cada nota hace "clic".
    edge = min(int(RATE * 0.004), n // 2)
    for i in range(edge):
        out[i] *= i / edge
        out[-1 - i] *= i / edge
    return out


def silence(seconds: float) -> list[float]:
    return [0.0] * int(RATE * seconds)


def mix(*tracks: list[float]) -> list[float]:
    n = max(len(t) for t in tracks)
    return [sum(t[i] for t in tracks if i < len(t)) for i in range(n)]


def echo(samples: list[float], delay: float = 0.09, gain: float = 0.28) -> list[float]:
    d = int(RATE * delay)
    out = samples + [0.0] * (d * 2)
    for i in range(d, len(out)):
        out[i] += out[i - d] * gain
    return out


def write(path: Path, samples: list[float], peak: float = 0.55) -> None:
    top = max(abs(s) for s in samples) or 1.0
    with wave.open(str(path), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes(b"".join(
            struct.pack("<h", int(s / top * peak * 32767)) for s in samples))
    print(f"{path}  {len(samples) / RATE:.2f} s")


def tono_aviso() -> list[float]:
    """Aviso corto: arpegio ascendente y una nota final que se apaga."""
    lead = []
    for name in ("E6", "G#6", "B6"):
        lead += pulse(freq(name), 0.055, duty=0.25, vol=0.9)
    lead += pulse(freq("E7"), 0.30, duty=0.25, vol=1.0, decay=1.0, vibrato=0.004)
    bass = silence(0.165) + pulse(freq("E5"), 0.22, duty=0.125, vol=0.45, decay=1.0)
    return echo(mix(lead, bass))


def tono_sudo() -> list[float]:
    """Pedido de sudo: llamada insistente, tres frases que suben y un remate."""
    lead, bass = [], []
    for root in ("A5", "B5", "C#6"):
        f0 = freq(root)
        for semis in (0, 4, 7, 12, 7, 4):          # arpegio mayor ida y vuelta
            lead += pulse(f0 * 2 ** (semis / 12), 0.06, duty=0.125, vol=0.85)
        lead += silence(0.05)
        bass += pulse(f0 / 2, 0.36, duty=0.25, vol=0.4, decay=0.6) + silence(0.05)
    for name, dur in (("E6", 0.09), ("E6", 0.09), ("A6", 0.42)):
        lead += pulse(freq(name), dur, duty=0.25, vol=1.0,
                      decay=1.0 if dur > 0.2 else 0.0, vibrato=0.005)
        lead += silence(0.03)
    bass += pulse(freq("A4"), 0.66, duty=0.25, vol=0.45, decay=1.0)
    # Pausa al final: la app lo repite unos segundos y así no suena pegado.
    return echo(mix(lead, bass), delay=0.11) + silence(0.45)


if __name__ == "__main__":
    out = Path(sys.argv[1] if len(sys.argv) > 1 else ".")
    out.mkdir(parents=True, exist_ok=True)
    write(out / "tono_aviso.wav", tono_aviso())
    write(out / "tono_sudo.wav", tono_sudo())
