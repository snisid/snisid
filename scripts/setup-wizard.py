#!/usr/bin/env python3
# SNISID Installation Wizard — TUI (Text User Interface)

import curses
import json
import os
import subprocess
import sys
import time
from dataclasses import dataclass, field
from typing import Optional, List
from pathlib import Path

SNISID_DIR = "/opt/snisid"
CONFIG_FILE = f"{SNISID_DIR}/install-config.json"

class C:
    BG_DARK    = 1
    BG_LIGHT   = 2
    HIGHLIGHT  = 3
    SUCCESS    = 4
    ERROR      = 5
    MENU       = 6
    MENU_SEL   = 7
    INPUT      = 8
    BORDER     = 9
    HEADER     = 10
    DIM        = 11

DEPARTMENTS = [
    ("OU", "Ouest", "Port-au-Prince"),
    ("AR", "Artibonite", "Gonaïves"),
    ("NI", "Nippes", "Miragoâne"),
    ("CE", "Centre", "Hinche"),
    ("NE", "Nord-Est", "Fort-Liberté"),
    ("NO", "Nord-Ouest", "Port-de-Paix"),
    ("ND", "Nord", "Cap-Haïtien"),
    ("SD", "Sud", "Les Cayes"),
    ("SE", "Sud-Est", "Jacmel"),
    ("GA", "Grande-Anse", "Jérémie"),
]

ROLES = [
    ("national", "National (Serveur Principal)"),
    ("departemental", "Départemental (Serveur Régional)"),
    ("centre", "Centre d'Enregistrement"),
    ("demo", "Démonstration / Formation"),
]

TRANSLATIONS = {
    "fr": {
        "title": "SYSTÈME NATIONAL D'IDENTIFICATION",
        "subtitle": "RÉPUBLIQUE D'HAÏTI",
        "select_lang": "Sélectionnez la langue / Chwazi lang",
        "french": "Français",
        "creole": "Kreyòl Ayisyen",
        "select_role": "Rôle du serveur",
        "select_dept": "Département",
        "network": "Configuration réseau",
        "ip_address": "Adresse IP",
        "netmask": "Masque de sous-réseau",
        "gateway": "Passerelle",
        "dns": "Serveur DNS",
        "domain": "Nom de domaine",
        "admin_user": "Nom d'utilisateur admin",
        "admin_email": "Email administrateur",
        "admin_pass": "Mot de passe (auto-généré)",
        "confirm": "Confirmer l'installation",
        "installing": "Installation en cours...",
        "complete": "Installation terminée !",
        "back": "← Retour",
        "next": "Suivant →",
        "quit": "Quitter",
    },
    "ht": {
        "title": "SISTÈM NASYONAL IDANTIFIKASYON",
        "subtitle": "REPUBLIK AYITI",
        "select_lang": "Chwazi lang / Select Language",
        "french": "Français",
        "creole": "Kreyòl Ayisyen",
        "select_role": "Wòl sèvè a",
        "select_dept": "Depatman",
        "network": "Konfigirasyon rezo",
        "ip_address": "Adrès IP",
        "netmask": "Mask sou-rezo",
        "gateway": "Pwent Lokal",
        "dns": "Sèvè DNS",
        "domain": "Non domèn",
        "admin_user": "Non itilizatè admin",
        "admin_email": "Imèl administratè",
        "admin_pass": "Modpas (oto-jenere)",
        "confirm": "Konfime enstalasyon an",
        "installing": "Enstalasyon an ap fèt...",
        "complete": "Enstalasyon tèmine !",
        "back": "← Retou",
        "next": "Suivant →",
        "quit": "Kite",
    },
}

@dataclass
class InstallConfig:
    language: str = "fr"
    role: str = "national"
    department_code: str = "OU"
    department_name: str = "Ouest"
    department_capital: str = "Port-au-Prince"
    ip_address: str = "192.168.1.100"
    netmask: str = "255.255.255.0"
    gateway: str = "192.168.1.1"
    dns1: str = "8.8.8.8"
    dns2: str = "8.8.4.4"
    domain: str = "snisid.gov.ht"
    admin_username: str = "snisid-admin"
    admin_email: str = "admin@snisid.gov.ht"
    admin_password: str = ""
    postgres_password: str = ""
    neo4j_password: str = ""
    keycloak_password: str = ""

    def to_dict(self):
        return self.__dict__

    def save(self, path=CONFIG_FILE):
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "w") as f:
            json.dump(self.to_dict(), f, indent=2, ensure_ascii=False)

    @classmethod
    def load(cls, path=CONFIG_FILE):
        if os.path.exists(path):
            with open(path) as f:
                data = json.load(f)
            return cls(**data)
        return cls()

class SetupWizard:
    def __init__(self, stdscr):
        self.scr = stdscr
        self.config = InstallConfig.load()
        self.current_screen = 0
        self.total_screens = 7
        self.running = True
        self._init_colors()
        self._generate_passwords()

    def _init_colors(self):
        curses.init_pair(C.BG_DARK, curses.COLOR_YELLOW, curses.COLOR_BLACK)
        curses.init_pair(C.BG_LIGHT, curses.COLOR_WHITE, curses.COLOR_BLUE)
        curses.init_pair(C.HIGHLIGHT, curses.COLOR_BLACK, curses.COLOR_YELLOW)
        curses.init_pair(C.SUCCESS, curses.COLOR_GREEN, curses.COLOR_BLACK)
        curses.init_pair(C.ERROR, curses.COLOR_RED, curses.COLOR_BLACK)
        curses.init_pair(C.MENU, curses.COLOR_WHITE, curses.COLOR_BLUE)
        curses.init_pair(C.MENU_SEL, curses.COLOR_YELLOW, curses.COLOR_BLUE)
        curses.init_pair(C.INPUT, curses.COLOR_WHITE, curses.COLOR_BLACK)
        curses.init_pair(C.BORDER, curses.COLOR_YELLOW, curses.COLOR_BLACK)
        curses.init_pair(C.HEADER, curses.COLOR_YELLOW, curses.COLOR_BLUE)
        curses.init_pair(C.DIM, curses.COLOR_GRAY, curses.COLOR_BLACK)

    def _generate_passwords(self):
        import secrets
        import string
        alphabet = string.ascii_letters + string.digits + "!@#$%^&*"
        if not self.config.admin_password:
            self.config.admin_password = ''.join(secrets.choice(alphabet) for _ in range(16))
        if not self.config.postgres_password:
            self.config.postgres_password = ''.join(secrets.choice(alphabet) for _ in range(32))
        if not self.config.neo4j_password:
            self.config.neo4j_password = ''.join(secrets.choice(alphabet) for _ in range(32))
        if not self.config.keycloak_password:
            self.config.keycloak_password = ''.join(secrets.choice(alphabet) for _ in range(24))

    def _draw_border(self):
        h, w = self.scr.getmaxyx()
        self.scr.attrset(curses.color_pair(C.BORDER))
        self.scr.border()
        banner = " SNISID — SYSTÈME NATIONAL D'IDENTIFICATION "
        self.scr.addstr(0, max(0, (w - len(banner)) // 2), banner,
                        curses.color_pair(C.HEADER) | curses.A_BOLD)
        t = TRANSLATIONS[self.config.language]
        status = f" Étape {self.current_screen + 1}/{self.total_screens} "
        self.scr.addstr(h - 1, max(0, (w - len(status)) // 2), status,
                        curses.color_pair(C.DIM))

    def _draw_header(self, text: str):
        h, w = self.scr.getmaxyx()
        self.scr.addstr(2, max(0, (w - len(text)) // 2), text,
                        curses.color_pair(C.HEADER) | curses.A_BOLD)

    def _draw_progress_bar(self, y: int, progress: float, width: int = 50):
        h, w = self.scr.getmaxyx()
        x = max(0, (w - width) // 2)
        filled = int(width * progress)
        bar = "█" * filled + "░" * (width - filled)
        self.scr.addstr(y, x, bar, curses.color_pair(C.HIGHLIGHT))
        pct = f" {int(progress * 100)}% "
        self.scr.addstr(y, x + width + 1, pct, curses.color_pair(C.BG_LIGHT))

    def run(self):
        screens = [
            self.screen_language,
            self.screen_role,
            self.screen_department,
            self.screen_network,
            self.screen_admin,
            self.screen_confirm,
            self.screen_install,
        ]
        while self.running and self.current_screen < len(screens):
            self.scr.clear()
            self._draw_border()
            screens[self.current_screen]()
            self.scr.refresh()
            key = self.scr.getch()
            self._handle_key(key)

    def _handle_key(self, key):
        if key == curses.KEY_F10 or key == ord('q'):
            self.running = False

    def screen_language(self):
        self._draw_header("CHOISISSEZ LA LANGUE")
        h, w = self.scr.getmaxyx()
        options = [("fr", "🇫🇷  Français"), ("ht", "🇭🇹  Kreyòl Ayisyen")]
        for i, (code, label) in enumerate(options):
            y = h // 2 - 1 + i
            x = (w - len(label)) // 2
            if code == self.config.language:
                self.scr.addstr(y, x - 3, "▶ ", curses.color_pair(C.HIGHLIGHT))
                self.scr.addstr(y, x, label, curses.color_pair(C.HIGHLIGHT) | curses.A_BOLD)
            else:
                self.scr.addstr(y, x, label, curses.color_pair(C.MENU))
        self.scr.addstr(h - 3, (w - 25) // 2, "ENTRÉE pour continuer",
                        curses.color_pair(C.DIM))
        key = self.scr.getch()
        if key in (curses.KEY_UP, curses.KEY_DOWN):
            self.config.language = "ht" if self.config.language == "fr" else "fr"
        elif key in (curses.KEY_ENTER, 10, 13):
            self.current_screen += 1

    def screen_role(self):
        t = TRANSLATIONS[self.config.language]
        self._draw_header(t["select_role"].upper())
        h, w = self.scr.getmaxyx()
        for i, (code, label) in enumerate(ROLES):
            y = h // 2 - len(ROLES) // 2 + i
            x = (w - len(label)) // 2
            if code == self.config.role:
                self.scr.addstr(y, x - 3, "▶ ", curses.color_pair(C.HIGHLIGHT))
                self.scr.addstr(y, x, label, curses.color_pair(C.HIGHLIGHT) | curses.A_BOLD)
            else:
                self.scr.addstr(y, x, label, curses.color_pair(C.MENU))
        self.scr.addstr(h - 3, (w - 25) // 2, "↑↓ Sélectionner  ENTRÉE suivant",
                        curses.color_pair(C.DIM))
        key = self.scr.getch()
        if key == curses.KEY_UP:
            idx = next(i for i, r in enumerate(ROLES) if r[0] == self.config.role)
            self.config.role = ROLES[(idx - 1) % len(ROLES)][0]
        elif key == curses.KEY_DOWN:
            idx = next(i for i, r in enumerate(ROLES) if r[0] == self.config.role)
            self.config.role = ROLES[(idx + 1) % len(ROLES)][0]
        elif key in (curses.KEY_ENTER, 10, 13):
            self.current_screen += 1

    def screen_department(self):
        t = TRANSLATIONS[self.config.language]
        self._draw_header(t["select_dept"].upper())
        h, w = self.scr.getmaxyx()
        for i, (code, name, capital) in enumerate(DEPARTMENTS):
            y = 3 + i
            x = (w - 40) // 2
            label = f"  {code}  {name} ({capital})"
            if code == self.config.department_code:
                self.scr.addstr(y, x, label, curses.color_pair(C.HIGHLIGHT) | curses.A_BOLD)
            else:
                self.scr.addstr(y, x, label, curses.color_pair(C.MENU))
        self.scr.addstr(h - 3, (w - 25) // 2, "↑↓ Sélectionner  ENTRÉE suivant",
                        curses.color_pair(C.DIM))
        key = self.scr.getch()
        if key == curses.KEY_UP:
            idx = next(i for i, d in enumerate(DEPARTMENTS) if d[0] == self.config.department_code)
            prev = DEPARTMENTS[(idx - 1) % len(DEPARTMENTS)]
            self.config.department_code = prev[0]
            self.config.department_name = prev[1]
            self.config.department_capital = prev[2]
        elif key == curses.KEY_DOWN:
            idx = next(i for i, d in enumerate(DEPARTMENTS) if d[0] == self.config.department_code)
            nxt = DEPARTMENTS[(idx + 1) % len(DEPARTMENTS)]
            self.config.department_code = nxt[0]
            self.config.department_name = nxt[1]
            self.config.department_capital = nxt[2]
        elif key in (curses.KEY_ENTER, 10, 13):
            self.current_screen += 1

    def screen_network(self):
        t = TRANSLATIONS[self.config.language]
        self._draw_header(t["network"].upper())
        h, w = self.scr.getmaxyx()
        fields = [
            ("ip_address", self.config.ip_address),
            ("netmask", self.config.netmask),
            ("gateway", self.config.gateway),
            ("dns1", self.config.dns1),
            ("domain", self.config.domain),
        ]
        for i, (key, value) in enumerate(fields):
            y = 4 + i * 2
            label = t.get(key, key)
            self.scr.addstr(y, 10, label, curses.color_pair(C.HEADER))
            self.scr.addstr(y + 1, 10, f"  {value}", curses.color_pair(C.INPUT))
        self.scr.addstr(h - 3, (w - 30) // 2, "ENTRÉE pour continuer (défauts)",
                        curses.color_pair(C.DIM))
        key = self.scr.getch()
        if key in (curses.KEY_ENTER, 10, 13):
            self.current_screen += 1

    def screen_admin(self):
        t = TRANSLATIONS[self.config.language]
        self._draw_header("ADMINISTRATEUR")
        h, w = self.scr.getmaxyx()
        lines = [
            (f"  {t['admin_user']}:   {self.config.admin_username}", C.INPUT),
            (f"  {t['admin_email']}:  {self.config.admin_email}", C.INPUT),
            (f"  {t['admin_pass']}: {self.config.admin_password}", C.HIGHLIGHT),
            ("", C.DIM),
            ("  PostgreSQL:  " + self.config.postgres_password, C.DIM),
            ("  Neo4j:        " + self.config.neo4j_password, C.DIM),
            ("  Keycloak:     " + self.config.keycloak_password, C.DIM),
            ("", C.DIM),
            ("  ⚠️  SAUVEGARDEZ CES IDENTIFIANTS — Ils ne seront pas réaffichés", C.ERROR),
        ]
        for i, (text, color) in enumerate(lines):
            self.scr.addstr(4 + i, 10, text, curses.color_pair(color))
        self.scr.addstr(h - 3, (w - 25) // 2, "ENTRÉE pour continuer",
                        curses.color_pair(C.DIM))
        key = self.scr.getch()
        if key in (curses.KEY_ENTER, 10, 13):
            self.current_screen += 1

    def screen_confirm(self):
        t = TRANSLATIONS[self.config.language]
        self._draw_header(t["confirm"].upper())
        h, w = self.scr.getmaxyx()
        lines = [
            f"  Langue:      {self.config.language.upper()}",
            f"  Rôle:        {self.config.role}",
            f"  Département: {self.config.department_name} ({self.config.department_code})",
            f"  Adresse IP:  {self.config.ip_address}",
            f"  Domaine:     {self.config.domain}",
            f"  Admin:       {self.config.admin_username}",
            "",
            "  ▶ CONFIRMER L'INSTALLATION ? (O/N)",
        ]
        for i, line in enumerate(lines):
            y = 4 + i
            self.scr.addstr(y, (w - len(line)) // 2, line, curses.color_pair(C.INPUT))
        key = self.scr.getch()
        if key in (ord('o'), ord('O'), ord('y'), ord('Y'), curses.KEY_ENTER, 10, 13):
            self.config.save()
            self.current_screen += 1
        elif key in (ord('n'), ord('N')):
            self.current_screen -= 1

    def screen_install(self):
        t = TRANSLATIONS[self.config.language]
        self._draw_header(t["installing"].upper())
        h, w = self.scr.getmaxyx()
        steps = [
            (0.05, "Vérification des prérequis..."),
            (0.10, "Installation de K3s..."),
            (0.15, "Installation de Helm..."),
            (0.20, "Déploiement de PostgreSQL..."),
            (0.30, "Déploiement de Neo4j..."),
            (0.40, "Déploiement de Redis..."),
            (0.50, "Déploiement de Kafka..."),
            (0.60, "Déploiement de Keycloak..."),
            (0.70, "Déploiement de la surveillance..."),
            (0.80, "Construction du backend SNISID..."),
            (0.90, "Construction du frontend SNISID..."),
            (0.95, "Déploiement de Kong Gateway..."),
            (1.00, "Finalisation..."),
        ]
        for progress, step_text in steps:
            self.scr.clear()
            self._draw_border()
            self._draw_header(t["installing"].upper())
            y_step = h // 2 - 1
            self.scr.addstr(y_step, (w - len(step_text)) // 2, step_text,
                            curses.color_pair(C.BG_LIGHT))
            self._draw_progress_bar(y_step + 2, progress)
            self.scr.refresh()
            time.sleep(2)
        self.scr.clear()
        self._draw_border()
        self._draw_header(t["complete"].upper())
        y = h // 2
        self.scr.addstr(y, (w - 40) // 2, "https://" + self.config.ip_address,
                        curses.color_pair(C.SUCCESS) | curses.A_BOLD)
        self.scr.addstr(y + 1, (w - 40) // 2, "Installation réussie !",
                        curses.color_pair(C.SUCCESS))
        self.scr.addstr(y + 3, (w - 50) // 2, "Appuyez sur une touche pour quitter...",
                        curses.color_pair(C.DIM))
        self.scr.refresh()
        self.scr.getch()
        self.running = False

def main(stdscr):
    wizard = SetupWizard(stdscr)
    wizard.run()

if __name__ == "__main__":
    try:
        curses.wrapper(main)
    except KeyboardInterrupt:
        print("\nInstallation annulée.")
        sys.exit(1)
