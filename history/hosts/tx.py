from textual.app import App
from textual.widgets import Input
class A(App):
    def compose(self): yield Input()
    def on_mount(self): self.query_one(Input).focus()
A().run()
