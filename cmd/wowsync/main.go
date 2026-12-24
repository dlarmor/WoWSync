package main
import("encoding/json";"flag";"fmt";"os";"github.com/dlarmor/WoWSync/internal/scanner")
func main(){ root:=flag.String("root",".","WoW root"); flag.Parse(); inv,err:=scanner.Scan(*root);if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}; b,_:=json.MarshalIndent(inv,"","  ");fmt.Println(string(b)) }
