// Seiteneffekt-Import: muss vor allen Bausteinen laufen, die Shadow-Roots anlegen (ES-Module werden in Import-Reihenfolge ausgewertet).
import { installValidation } from "./validate.ts";
installValidation();
